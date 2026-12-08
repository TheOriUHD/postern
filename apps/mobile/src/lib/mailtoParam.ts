/**
 * A mailto: link as a route parameter. The router decodes parameters more than once, which
 * turns an encoded "&" in a subject or text into a separator and cuts the message off, so
 * the link travels as hex: nothing in it can be decoded by accident.
 */
export function mailtoParam(url: string): string {
  return Array.from(encodeURIComponent(url), (c) => c.charCodeAt(0).toString(16).padStart(2, "0")).join("");
}

export function mailtoFromParam(param: string): string | null {
  if (!/^(?:[0-9a-f]{2})+$/i.test(param)) return null;
  try {
    return decodeURIComponent(param.replace(/../g, (h) => String.fromCharCode(parseInt(h, 16))));
  } catch {
    return null;
  }
}
