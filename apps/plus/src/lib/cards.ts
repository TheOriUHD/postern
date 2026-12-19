/** Card checks for the checkout page. The provider checks again; this catches typos early. */

export function digitsOnly(s: string): string {
  return s.replace(/\D/g, "");
}

export function luhn(number: string): boolean {
  const d = digitsOnly(number);
  if (d.length < 12 || d.length > 19) return false;
  let sum = 0;
  let double = false;
  for (let i = d.length - 1; i >= 0; i--) {
    let n = d.charCodeAt(i) - 48;
    if (double) {
      n *= 2;
      if (n > 9) n -= 9;
    }
    sum += n;
    double = !double;
  }
  return sum % 10 === 0;
}

export type CardBrand = "visa" | "mastercard" | "amex" | "unknown";

export function brandOf(number: string): CardBrand {
  const d = digitsOnly(number);
  if (/^4/.test(d)) return "visa";
  if (/^(5[1-5]|2(2[2-9]|[3-6]\d|7[01]|720))/.test(d)) return "mastercard";
  if (/^3[47]/.test(d)) return "amex";
  return "unknown";
}

/** "4242424242424242" → "4242 4242 4242 4242" (Amex: 4-6-5). */
export function formatCardNumber(input: string): string {
  const d = digitsOnly(input).slice(0, 19);
  if (brandOf(d) === "amex") return [d.slice(0, 4), d.slice(4, 10), d.slice(10, 15)].filter(Boolean).join(" ");
  return d.replace(/(\d{4})(?=\d)/g, "$1 ");
}

/** "1230" or "12/30" or "12 / 2030" → {month: 12, year: 2030}; null if it isn't a date. */
export function parseExpiry(input: string): { month: number; year: number } | null {
  const m = /^\s*(\d{1,2})\s*\/?\s*(\d{2}|\d{4})\s*$/.exec(input.length === 4 && /^\d{4}$/.test(input) ? `${input.slice(0, 2)}/${input.slice(2)}` : input);
  if (!m) return null;
  const month = Number(m[1]);
  let year = Number(m[2]);
  if (month < 1 || month > 12) return null;
  if (year < 100) year += 2000;
  return { month, year };
}

/** Valid through the last day of the expiry month. */
export function expiryInFuture(exp: { month: number; year: number }, now: Date = new Date()): boolean {
  const y = now.getFullYear();
  const m = now.getMonth() + 1;
  if (exp.year > y + 20) return false;
  return exp.year > y || (exp.year === y && exp.month >= m);
}

/** "12/30" while typing. */
export function formatExpiry(input: string): string {
  const d = digitsOnly(input).slice(0, 4);
  if (d.length <= 2) return d;
  return `${d.slice(0, 2)}/${d.slice(2)}`;
}

export function cvcValid(cvc: string, brand: CardBrand): boolean {
  return brand === "amex" ? /^\d{4}$/.test(cvc) : /^\d{3,4}$/.test(cvc);
}

export interface CardInput {
  name: string;
  number: string;
  expiry: string;
  cvc: string;
}

export type CardField = keyof CardInput;

/** Field → problem, for the fields that have one. Empty object: the card looks fine. */
export function validateCard(card: CardInput, now: Date = new Date()): Partial<Record<CardField, "required" | "invalid" | "expired">> {
  const errors: Partial<Record<CardField, "required" | "invalid" | "expired">> = {};
  if (!card.name.trim()) errors.name = "required";
  const number = digitsOnly(card.number);
  if (!number) errors.number = "required";
  else if (!luhn(number)) errors.number = "invalid";
  const exp = card.expiry.trim() ? parseExpiry(card.expiry) : null;
  if (!card.expiry.trim()) errors.expiry = "required";
  else if (!exp) errors.expiry = "invalid";
  else if (!expiryInFuture(exp, now)) errors.expiry = "expired";
  if (!card.cvc.trim()) errors.cvc = "required";
  else if (!cvcValid(card.cvc.trim(), brandOf(number))) errors.cvc = "invalid";
  return errors;
}

export function isCardEmpty(card: CardInput): boolean {
  return !card.name.trim() && !digitsOnly(card.number) && !card.expiry.trim() && !card.cvc.trim();
}

/** What a test-card button fills in: the number, a date three years ahead and CVC 123. */
export function testCardFill(number: string, now: Date = new Date()): Pick<CardInput, "number" | "expiry" | "cvc"> {
  const yy = String((now.getFullYear() + 3) % 100).padStart(2, "0");
  return { number: formatCardNumber(number), expiry: `12/${yy}`, cvc: "123" };
}
