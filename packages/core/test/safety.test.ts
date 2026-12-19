import { describe, expect, it } from "vitest";
import { isTrackingParam, stripTrackingParams, stripTrackingParamsCounted } from "../src/util/linkTracking";
import { checkRecipients, isExternalRecipient, organisationOf } from "../src/util/recipientChecks";

describe("link tracking", () => {
  it("knows the parameters, case-insensitively", () => {
    expect(isTrackingParam("utm_source")).toBe(true);
    expect(isTrackingParam("UTM_Campaign")).toBe(true);
    expect(isTrackingParam("FBCLID")).toBe(true);
    expect(isTrackingParam("_hsenc")).toBe(true);
    expect(isTrackingParam("trk_sid")).toBe(true);
    expect(isTrackingParam("utm")).toBe(false);
    expect(isTrackingParam("id")).toBe(false);
    expect(isTrackingParam("page")).toBe(false);
  });

  it("removes tracking parameters and keeps the rest in order, with the fragment", () => {
    expect(stripTrackingParams("https://shop.example/p?id=7&utm_source=news&color=red&fbclid=abc#reviews")).toBe("https://shop.example/p?id=7&color=red#reviews");
    expect(stripTrackingParamsCounted("https://x.example/?utm_source=a&utm_medium=b&mc_eid=c")).toEqual({ url: "https://x.example/", removed: 3 });
    expect(stripTrackingParams("http://x.example/a?gclid=1#top")).toBe("http://x.example/a#top");
  });

  it("keeps the encoding of what stays", () => {
    expect(stripTrackingParams("https://x.example/s?q=a%20b+c&utm_term=x&next=%2Fhome")).toBe("https://x.example/s?q=a%20b+c&next=%2Fhome");
    expect(stripTrackingParams("https://x.example/s?utm%5Fsource=x&a=1")).toBe("https://x.example/s?a=1");
  });

  it("leaves links without tracking, and other schemes, alone", () => {
    for (const u of ["https://x.example/a?b=1", "https://x.example/", "mailto:a@b.example?subject=utm_source", "ftp://x.example/?utm_source=a", "https://x.example/#utm_source=a"]) {
      expect(stripTrackingParamsCounted(u)).toEqual({ url: u, removed: 0 });
    }
  });
});

const A = (email: string) => ({ email });

describe("recipient checks", () => {
  it("finds the organisation of the sender, not for public mail services", () => {
    expect(organisationOf("me@mail.example.co.uk")).toBe("example.co.uk");
    expect(organisationOf("me@northwind.studio")).toBe("northwind.studio");
    expect(organisationOf("me@gmail.com")).toBeNull();
    expect(organisationOf("me@gmx.de")).toBeNull();
  });

  it("marks recipients outside the organisation", () => {
    expect(isExternalRecipient("ana@partner.example", "me@northwind.studio")).toBe(true);
    expect(isExternalRecipient("lena@eu.northwind.studio", "me@northwind.studio")).toBe(false);
    expect(isExternalRecipient("ana@partner.example", "me@gmail.com")).toBe(false);
    const r = checkRecipients({ from: "me@northwind.studio", to: [A("Lena@northwind.studio"), A("ana@partner.example")], cc: [A("ANA@partner.example"), A("bo@acme.example")], bcc: [], warnExternal: true });
    expect(r.organisation).toBe("northwind.studio");
    expect(r.external).toEqual(["ana@partner.example", "bo@acme.example"]);
    expect(r.total).toBe(3);
    expect(checkRecipients({ from: "me@northwind.studio", to: [A("ana@partner.example")], cc: [], bcc: [], warnExternal: false }).external).toEqual([]);
  });

  it("counts Reply all to many people", () => {
    const many = Array.from({ length: 10 }, (_, i) => A(`p${i}@northwind.studio`));
    expect(checkRecipients({ from: "me@northwind.studio", to: many, cc: [], bcc: [], warnExternal: true, replyAll: true }).replyAllMany).toBe(10);
    expect(checkRecipients({ from: "me@northwind.studio", to: many.slice(0, 9), cc: [], bcc: [], warnExternal: true, replyAll: true }).replyAllMany).toBeNull();
    expect(checkRecipients({ from: "me@northwind.studio", to: many, cc: [], bcc: [], warnExternal: true }).replyAllMany).toBeNull();
  });

  it("notices a Reply all to mail the user got by Bcc", () => {
    const base = { from: "me@northwind.studio", to: [A("a@x.example")], cc: [], bcc: [], warnExternal: true, replyAll: true, myEmails: ["Me@northwind.studio", "me@gmail.com"] };
    expect(checkRecipients({ ...base, original: { to: [A("a@x.example")], cc: [A("b@x.example")] } }).wasBcc).toBe(true);
    expect(checkRecipients({ ...base, original: { to: [A("a@x.example")], cc: [A("me@gmail.com")] } }).wasBcc).toBe(false);
    expect(checkRecipients({ ...base, replyAll: false, original: { to: [A("a@x.example")], cc: [] } }).wasBcc).toBe(false);
  });

  it("suggests Bcc for many visible recipients from different places", () => {
    const strangers = Array.from({ length: 16 }, (_, i) => A(`p${i}@site${i}.example`));
    const colleagues = Array.from({ length: 16 }, (_, i) => A(`p${i}@bigcorp.example`));
    expect(checkRecipients({ from: "me@gmail.com", to: strangers, cc: [], bcc: [], warnExternal: true }).suggestBcc).toBe(true);
    expect(checkRecipients({ from: "me@gmail.com", to: strangers.slice(0, 15), cc: [], bcc: [], warnExternal: true }).suggestBcc).toBe(false);
    expect(checkRecipients({ from: "me@gmail.com", to: colleagues, cc: [], bcc: [], warnExternal: true }).suggestBcc).toBe(false);
    expect(checkRecipients({ from: "me@gmail.com", to: [], cc: [], bcc: strangers, warnExternal: true }).suggestBcc).toBe(false);
  });
});
