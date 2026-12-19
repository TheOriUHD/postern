// @vitest-environment jsdom
import { Editor } from "@tiptap/react";
import { describe, expect, it } from "vitest";
import { composeExtensions, unquoteEmptyLine } from "./composeExtensions";
import { toComposeHtml } from "./composeHtml";

const make = () => new Editor({ element: document.createElement("div"), extensions: composeExtensions() });

describe("quote on an emptied line", () => {
  const emptied = () => {
    const ed = make();
    ed.commands.insertContent("hello");
    ed.commands.toggleBlockquote();
    // Character deletion, as typing does it: the empty line stays quoted.
    ed.view.dispatch(ed.state.tr.delete(2, 7));
    expect(ed.isActive("blockquote")).toBe(true);
    return ed;
  };
  it("toggling quote off leaves a normal line", () => {
    const ed = emptied();
    ed.commands.toggleBlockquote();
    expect(ed.isActive("blockquote")).toBe(false);
    ed.commands.insertContent("x");
    expect(toComposeHtml(ed.getJSON())).not.toContain("blockquote");
  });
  it("Backspace unquotes", () => {
    const ed = emptied();
    expect(unquoteEmptyLine(ed)).toBe(true);
    expect(ed.isActive("blockquote")).toBe(false);
  });
});
