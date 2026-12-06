import { describe, expect, it } from "vitest";
import { tidyBlockedImages } from "../src/util/images";

describe("pictures that are not shown", () => {
  it("become a quiet box of the picture's size, with its description", () => {
    const out = tidyBlockedImages('<p>a</p><img alt="Logo" width="120" height="40"><img width="1" height="1"><img src="/img/1">');
    expect(out).toContain('<span class="mc-img-off" role="img" aria-label="Image not loaded: Logo" style="width:120px;height:40px">Logo</span>');
    expect(out).not.toContain('width="1"');
    expect(out).toContain('<img src="/img/1">');
  });

  it("keep the newsletter layout of a blocked hero picture instead of an empty frame", () => {
    // What the server sends for a Klaviyo hero picture while pictures are blocked.
    const out = tidyBlockedImages('<td><img style="display: block; width: 100%; max-width: 600px; height: auto" width="600"/></td>');
    expect(out).toBe('<td><span class="mc-img-off" role="img" aria-label="Image not loaded" style="width:600px;display: block; width: 100%; max-width: 600px; height: auto"></span></td>');
  });

  it("disappear when they say nothing and have no size", () => {
    expect(tidyBlockedImages("<p>x</p><img>")).toBe("<p>x</p>");
  });

  it("use the label given", () => {
    expect(tidyBlockedImages('<img alt="A" width="10">', "Bild nicht geladen")).toContain('aria-label="Bild nicht geladen: A"');
  });
});
