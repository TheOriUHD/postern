import type { MailClient } from "@postern/core";
import type { ID, Rule } from "@postern/protocol";
import { Plus, Settings2, Zap } from "lucide-react";
import { useEffect, useMemo, useRef } from "react";
import { useNavigate } from "react-router";
import { toast } from "sonner";
import { useSorted } from "../../app/hooks";
import { useMC } from "../../app/session";
import { useMailRoute } from "../../app/ui";
import { IconButton, Keys, Menu, MenuContent, MenuItem, MenuLabel, MenuSep, MenuTrigger } from "../../components/ui";
import { errorText } from "../../lib/errors";
import { t } from "../../lib/i18n";
import { isMac, isTypingTarget } from "../../lib/shortcuts";
import { onConversationList, targetIds } from "../palette/commands";
import { quickStepCombo, quickStepKey, quickSteps, runResultText } from "../settings/ruleModel";
import { QuickStepGlyph } from "./quickStepIcons";

/**
 * Quick Steps: rules that run only when started by hand (trigger "manual"). They run on the Hub
 * (POST /rules/{id}/run) on the conversations picked here; the toast says what happened and leads
 * to Rule activity, where each change can be undone.
 */
export async function runQuickStep(mc: MailClient, rule: Rule, threadIds: ID[], openActivity: () => void): Promise<void> {
  if (!threadIds.length) return;
  const id = `qs-${rule.id}`;
  toast.loading(t("{name}: running…", { name: rule.name }), { id });
  try {
    const res = await mc.api.rules.run(rule.id, { threadIds });
    toast(runResultText(rule.name, res), { id, action: { label: t("Rule activity"), onClick: openActivity }, duration: 6000 });
  } catch (e) {
    toast.error(t("{name} didn't run. {reason}", { name: rule.name, reason: errorText(e) }), { id });
  }
}

export function useQuickSteps(): Rule[] {
  const rules = useSorted("rule");
  return useMemo(() => quickSteps(rules), [rules]);
}

/** The toolbar buttons (Quick Steps with "Show in the toolbar") and the Quick Steps menu, for these conversations. */
export function QuickStepsToolbar({ threadIds }: { threadIds: ID[] }) {
  const mc = useMC();
  const navigate = useNavigate();
  const steps = useQuickSteps();
  const run = (r: Rule) => void runQuickStep(mc, r, threadIds, () => navigate("/settings/rule-activity"));
  const shown = steps.filter((r) => r.quickStep?.toolbar);
  return (
    <>
      {shown.map((r) => (
        <IconButton key={r.id} label={r.name} keys={r.quickStep?.shortcut ? quickStepCombo(r.quickStep.shortcut, isMac) : undefined} onClick={() => run(r)}>
          <QuickStepGlyph icon={r.quickStep?.icon} />
        </IconButton>
      ))}
      <Menu>
        <MenuTrigger asChild>
          <IconButton label={t("Quick Steps")}>
            <Zap />
          </IconButton>
        </MenuTrigger>
        <MenuContent align="start">
          <MenuLabel>{t("Quick Steps")}</MenuLabel>
          {steps.map((r) => (
            <MenuItem key={r.id} icon={<QuickStepGlyph icon={r.quickStep?.icon} />} right={r.quickStep?.shortcut ? <Keys keys={quickStepCombo(r.quickStep.shortcut, isMac)} /> : undefined} onSelect={() => run(r)}>
              {r.name}
              {r.mode === "test" ? ` (${t("Test")})` : ""}
            </MenuItem>
          ))}
          {steps.length > 0 && <MenuSep />}
          <MenuItem icon={<Plus />} onSelect={() => navigate("/settings/rules?new=quickstep")}>
            {t("New Quick Step…")}
          </MenuItem>
          {steps.length > 0 && (
            <MenuItem icon={<Settings2 />} onSelect={() => navigate("/settings/rules")}>
              {t("Manage Quick Steps")}
            </MenuItem>
          )}
        </MenuContent>
      </Menu>
    </>
  );
}

/** ⌃⌘1–9 on a Mac, Ctrl+Shift+1–9 elsewhere: run the Quick Step with that number on the selection or the open conversation. */
export function useQuickStepShortcuts(enabled: boolean): void {
  const mc = useMC();
  const navigate = useNavigate();
  const route = useMailRoute();
  const steps = useQuickSteps();
  const ref = useRef({ route, steps });
  ref.current = { route, steps };
  useEffect(() => {
    if (!enabled) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.isComposing) return;
      const n = quickStepKey(e, isMac);
      if (!n) return;
      const { route: r, steps: list } = ref.current;
      const rule = list.find((x) => x.quickStep?.shortcut === n);
      if (!rule || !onConversationList(r)) return;
      const target = e.target as HTMLElement | null;
      if (isTypingTarget(target) || target?.closest?.('[role="dialog"]')) return;
      const ids = targetIds(r.threadId);
      if (!ids.length) return;
      e.preventDefault();
      void runQuickStep(mc, rule, ids, () => navigate("/settings/rule-activity"));
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [enabled, mc, navigate]);
}
