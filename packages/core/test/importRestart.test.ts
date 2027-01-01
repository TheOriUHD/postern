import { describe, expect, it } from "vitest";
import { ApiError, type ApiClient } from "../src/api";
import { ImportInterruptedError, runImport } from "../src/importer";

/** A Hub whose job answers `answers` in turn while it runs. */
function hub(answers: Array<"running" | "done" | ApiError>): ApiClient {
  const job = (state: string) => ({ id: "imp_1", folderId: "f", format: "mbox", state, imported: state === "done" ? 2 : 0, failed: 0 });
  return {
    imports: {
      create: async () => job("uploading"),
      data: async () => job("uploading"),
      finish: async () => job("running"),
      cancel: async () => undefined,
      get: async () => {
        const a = answers.shift()!;
        if (a instanceof ApiError) throw a;
        return job(a);
      },
    },
  } as unknown as ApiClient;
}

const file = Object.assign(new Blob(["From a@b\n\n"]), { name: "old.mbox" });
const run = (api: ApiClient) => runImport(api, { folderId: "f", files: [file], pollMs: 1 });

describe("an import while the Hub restarts", () => {
  it("waits out a moment without an answer", async () => {
    const r = await run(hub([new ApiError(0, "network", "offline"), new ApiError(502, "internal", "bad gateway"), "done"]));
    expect(r.imported).toBe(2);
  });

  it("says the import stopped when the Hub no longer has it", async () => {
    await expect(run(hub([new ApiError(404, "not_found", "Import not found")]))).rejects.toBeInstanceOf(ImportInterruptedError);
  });
});
