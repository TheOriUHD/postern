#if DEBUG
import AppKit
import Foundation
import PosternKit

/// Development only: drives a mail window from a script (POSTERN_DEV_SCRIPT, one step per
/// line or separated by ";"), so actions can be checked end to end against a development
/// Hub without clicking. Each step is logged to POSTERN_DEV_LOG (default: tmp/devscript.log).
///
///     wait 2 · go inbox|starred|drafts|outbox|<view> · open <n> · select <n,n> · selectall
///     do <shortcut action id> · undo · search <text> · clear
///     snooze <minutes> · followup <minutes> · tag <name> · move <folder path>
///     compose <to>|<subject>|<text> · reply <text> · replyall <text> · forward <to>|<text>
///     attach <path> · send · state · palette <query> · lock · markup · sort <date|from|subject|size> [asc|desc] · filter <unread,flagged…>
///     conversations on|off
@MainActor
enum DevScript {
    static var started = false
    static func run(_ script: String, model: WindowModel) async {
        let steps = script.split(whereSeparator: { $0 == "\n" || $0 == ";" }).map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
        log("start \(steps.count) steps")
        var composing: ComposeModel?
        for step in steps {
            let parts = step.split(separator: " ", maxSplits: 1).map(String.init)
            let cmd = parts[0]
            let arg = parts.count > 1 ? parts[1] : ""
            switch cmd {
            case "wait":
                try? await Task.sleep(for: .milliseconds(Int((Double(arg) ?? 1) * 1000)))
            case "go":
                let item: SidebarItem = arg == "drafts" ? .drafts : arg == "outbox" ? .outbox : .view(arg)
                model.go(to: item)
                await settle(model)
            case "open":
                if let n = Int(arg), model.list.threads.indices.contains(n) { model.selection = [model.list.threads[n].rowKey] }
                try? await Task.sleep(for: .milliseconds(800))
            case "select":
                let ns = arg.split(separator: ",").compactMap { Int($0) }
                model.selection = Set(ns.filter { model.list.threads.indices.contains($0) }.map { model.list.threads[$0].rowKey })
            case "sort":
                let p = arg.split(separator: " ").map(String.init)
                if let sort = p.first.flatMap(ListSort.init(rawValue:)) { model.setSort(sort, order: p.count > 1 ? ListOrder(rawValue: p[1]) : nil) }
                await settle(model)
            case "filter":
                model.filters = Set(arg.split(separator: ",").compactMap { QuickFilter(rawValue: String($0)) })
                await settle(model)
            case "conversations":
                let on = arg != "off"
                model.updateSettings(SettingsPatch(account: ["conversationView": .bool(on)])) { $0.conversationView = on }
                await settle(model)
            case "selectall":
                model.selectAll()
            case "do":
                ShortcutAction.perform(arg, model: model)
            case "undo":
                model.undo()
            case "search":
                model.searchText = arg
                model.submitSearch()
                await settle(model)
            case "clear":
                model.clearSearch()
                await settle(model)
            case "snooze":
                model.snooze(model.selection, until: Date().addingTimeInterval((Double(arg) ?? 60) * 60))
            case "followup":
                model.followUp(model.selection, at: Date().addingTimeInterval((Double(arg) ?? 60) * 60))
            case "tag":
                if let t = model.store.tags.first(where: { $0.name == arg }) { model.setTag(model.selection, tag: t, add: true) } else {
                    await model.createTag(named: arg, for: model.selection)
                }
            case "move":
                if let f = model.store.folders.first(where: { $0.path == arg }) { model.move(model.selection, to: f) }
            case "compose":
                let f = arg.split(separator: "|", omittingEmptySubsequences: false).map(String.init)
                let c = ComposeModel(store: model.store, request: .new(to: [Address(name: nil, email: f[0])]))
                await c.load()
                if f.count > 1 { c.subject = f[1] }
                if f.count > 2 { c.editor.setHTML("<p>\(RichTextHTML.escapeText(f[2]))</p>", images: [:]) }
                composing = c
            case "reply", "replyall":
                model.reply(cmd == "reply" ? .reply : .replyAll)
                try? await Task.sleep(for: .milliseconds(1500))
                composing = model.inlineReply
                if let c = composing { c.editor.setHTML("<p>\(RichTextHTML.escapeText(arg))</p>", images: [:]) }
            case "forward":
                let f = arg.split(separator: "|", omittingEmptySubsequences: false).map(String.init)
                guard let m = model.detail?.messages.last(where: { !$0.isDraft }), let d = model.detail else { break }
                let c = ComposeModel(store: model.store, request: .init(kind: .reply(mode: .forward, messageId: m.id, threadId: d.threadId)))
                await c.load()
                c.to = [Address(name: nil, email: f[0])]
                if f.count > 1 { c.editor.setHTML("<p>\(RichTextHTML.escapeText(f[1]))</p>", images: [:]) }
                composing = c
            case "attach":
                composing?.attach(urls: [URL(fileURLWithPath: arg)])
                try? await Task.sleep(for: .seconds(2))
            case "send":
                guard let c = composing else { log("send: nothing composed"); break }
                let problems = c.problems()
                if !problems.isEmpty { log("send problems: \(problems)") }
                if let item = await c.send() {
                    ComposeView.announce(item, model: c)
                    log("sent \(item.id)")
                    if model.inlineReply === c { model.endInlineReply() }
                } else {
                    log("send failed: \(c.phase)")
                }
                composing = nil
            case "state":
                break
            case "shot":
                log("SHOT \(arg)")
                try? await Task.sleep(for: .milliseconds(2500))
            case "appearance":
                NSApp.appearance = NSAppearance(named: arg == "dark" ? .darkAqua : .aqua)
                try? await Task.sleep(for: .milliseconds(600))
            case "window":
                switch arg {
                case "compose": ComposeRouter.shared.open(.new())
                case "draft": if let c = composing { ComposeRouter.shared.open(.init(kind: .draft(id: c.draftId))) }
                default: break
                }
                try? await Task.sleep(for: .milliseconds(1500))
            case "sheet":
                switch arg {
                case "palette": model.paletteShown = true
                case "help": model.helpShown = true
                case "snooze": model.picker = .snooze(model.selection)
                case "move": model.picker = .move(model.selection)
                case "tagpicker": model.picker = .tag(model.selection)
                case "source": model.sourceMessage = model.detail?.messages.last
                default: model.paletteShown = false; model.helpShown = false; model.picker = nil; model.sourceMessage = nil
                }
                try? await Task.sleep(for: .milliseconds(800))
            case "replybox":
                model.reply(.reply)
                try? await Task.sleep(for: .milliseconds(1500))
                composing = model.inlineReply
                if let c = composing, !arg.isEmpty { c.editor.setHTML("<p>\(RichTextHTML.escapeText(arg))</p>", images: [:]) }
            case "endreply":
                model.endInlineReply()
            case "expand":
                model.detail?.expandAll()
            case "palette":
                CommandPalette.devQuery = arg
                model.paletteShown = true
                try? await Task.sleep(for: .milliseconds(800))
            case "lock":
                AppLock.shared.lockNow()
                try? await Task.sleep(for: .milliseconds(600))
            case "markup":
                // The first picture or PDF in the open conversation, in Markup.
                guard let a = model.detail?.messages.flatMap(\.fileAttachments).first(where: AttachmentMarkup.canMarkUp) else { log("markup: nothing to mark up"); break }
                let url = try? await AttachmentFiles.shared.file(for: a, api: model.store.api)
                if let url { AttachmentMarkup.shared.start(url) { log("markup done: \($0.path)") } }
                try? await Task.sleep(for: .milliseconds(1500))
            default:
                log("unknown step: \(step)")
            }
            log("\(step) → \(describe(model))")
        }
        log("done")
    }

    private static func settle(_ model: WindowModel) async {
        for _ in 0..<40 {
            try? await Task.sleep(for: .milliseconds(150))
            if !model.list.isLoading { break }
        }
    }

    private static func describe(_ model: WindowModel) -> String {
        let rows = model.list.threads.prefix(6).map { t in
            "\(t.isUnread ? "•" : " ")\(t.flagged ? "★" : " ")\(t.subject.prefix(40))"
        }.joined(separator: " | ")
        return "[\(model.title)] \(model.list.threads.count) threads, sel \(model.selection.count): \(rows)"
    }

    static func log(_ line: String) {
        let path = ProcessInfo.processInfo.environment["POSTERN_DEV_LOG"] ?? (NSTemporaryDirectory() + "devscript.log")
        let text = "\(Date().formatted(.iso8601)) \(line)\n"
        if let h = FileHandle(forWritingAtPath: path) {
            h.seekToEndOfFile()
            h.write(Data(text.utf8))
            try? h.close()
        } else {
            try? text.write(toFile: path, atomically: true, encoding: .utf8)
        }
    }
}
#endif
