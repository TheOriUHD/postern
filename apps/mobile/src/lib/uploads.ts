import { ApiError, type MailClient } from "@postern/core";
import { CLIENT_HEADER, type Upload } from "@postern/protocol";

export interface PickedFile {
  uri: string;
  name: string;
  mimeType?: string;
  size?: number;
}

export interface UploadTask {
  done: Promise<Upload>;
  cancel(): void;
}

/** Many mail services refuse messages whose attachments add up to more than this. */
export const ATTACHMENT_WARN_BYTES = 25 * 1024 * 1024;

const TIMEOUT_MS = 300_000;

/**
 * Uploads one attachment and reports how far it is (0…1).
 *
 * With a real server this is one XMLHttpRequest, the only request type in React
 * Native that reports upload progress; the file goes from disk to the socket
 * without passing through JavaScript. Demo mode has no server, and while the mail
 * service on this device is starting requests have to wait in the client's own
 * queue, so both go through the client (no progress, same result).
 */
export function uploadAttachment(opts: {
  client: MailClient;
  /** Bearer token and access-gateway headers (useDownloadHeaders). */
  headers: Record<string, string>;
  demo: boolean;
  file: PickedFile;
  onProgress: (fraction: number) => void;
}): UploadTask {
  const { client, file } = opts;
  const type = file.mimeType ?? "application/octet-stream";
  const form = new FormData();
  const part = { uri: file.uri, name: file.name, type };
  form.append("file", part as unknown as Blob);

  const direct = !opts.demo && !client.api.held && !!opts.headers.Authorization;
  if (!direct) {
    if (opts.demo) {
      // The demo server reads the form with FormData.get, which React Native's FormData lacks.
      (form as unknown as { get: (k: string) => unknown }).get = (k: string) => (k === "file" ? { name: file.name, type, size: file.size ?? 0 } : null);
    }
    const ctrl = new AbortController();
    return {
      done: client.api.request<Upload>("POST", "/uploads", { body: form, timeoutMs: TIMEOUT_MS, signal: ctrl.signal }),
      cancel: () => ctrl.abort(),
    };
  }

  const xhr = new XMLHttpRequest();
  const done = new Promise<Upload>((resolve, reject) => {
    xhr.open("POST", client.api.url("/uploads"));
    for (const [k, v] of Object.entries(opts.headers)) xhr.setRequestHeader(k, v);
    xhr.setRequestHeader(CLIENT_HEADER, client.api.client);
    xhr.setRequestHeader("Accept", "application/json");
    xhr.timeout = TIMEOUT_MS;
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable && e.total > 0) opts.onProgress(Math.min(1, e.loaded / e.total));
    };
    xhr.onload = () => {
      let data: unknown;
      try {
        data = JSON.parse(xhr.responseText);
      } catch {
        data = undefined;
      }
      if (xhr.status >= 200 && xhr.status < 300 && data && typeof (data as Upload).id === "string") {
        resolve(data as Upload);
        return;
      }
      const error = (data as { error?: { code?: string; message?: string; details?: unknown } } | undefined)?.error;
      const code = (error?.code ?? (xhr.status === 401 ? "unauthorized" : xhr.status === 413 ? "too_large" : "internal")) as ApiError["code"];
      reject(new ApiError(xhr.status, code, error?.message || `Request failed (${xhr.status})`, error?.details));
    };
    xhr.onerror = () => reject(new ApiError(0, "network", "Network error"));
    xhr.ontimeout = () => reject(new ApiError(0, "timeout", "Timed out"));
    xhr.onabort = () => reject(new ApiError(0, "aborted", "Request canceled"));
    xhr.send(form);
  });
  return { done, cancel: () => xhr.abort() };
}
