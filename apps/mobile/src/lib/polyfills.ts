import * as ExpoCrypto from "expo-crypto";

/**
 * Hermes has no Web Crypto. core uses crypto.randomUUID / getRandomValues for
 * command ids, so provide both from expo-crypto (CSPRNG-backed).
 */
const g = globalThis as { crypto?: Partial<Crypto> };
g.crypto ??= {};
if (typeof g.crypto.getRandomValues !== "function") {
  g.crypto.getRandomValues = (<T extends ArrayBufferView | null>(array: T): T => ExpoCrypto.getRandomValues(array as never) as T) as Crypto["getRandomValues"];
}
if (typeof g.crypto.randomUUID !== "function") {
  g.crypto.randomUUID = (() => ExpoCrypto.randomUUID()) as Crypto["randomUUID"];
}

/**
 * Hermes ships Intl.DateTimeFormat but not Intl.RelativeTimeFormat, which
 * core's date helpers use ("Yesterday", "5 minutes ago"). This is a small
 * implementation of format() with numeric "auto" | "always".
 *
 * Dates follow the system language (DateTimeFormat does that natively), so the
 * relative words must too: "Gestern" next to "Mo." and "4. März", not
 * "Yesterday". The languages below are covered; for any other system language
 * `dateLocale()` (lib/dates.ts) pins every formatter to English, so the two
 * never mix.
 */
type RtfUnit = "second" | "minute" | "hour" | "day" | "week" | "month" | "quarter" | "year";

interface RelativeWords {
  now: string;
  today: string;
  tomorrow: string;
  yesterday: string;
  /** "{0}" is the amount with its unit ("5 minutes"). */
  past: string;
  future: string;
  /** [one, other], in the grammatical form used after `past` / `future`. */
  units: Record<Exclude<RtfUnit, "quarter">, readonly [string, string]>;
  /** Extra numeric-"auto" words, keyed "<unit>:<value>". */
  auto?: Record<string, string>;
}

const WORDS: Record<string, RelativeWords> = {
  en: {
    now: "now",
    today: "today",
    tomorrow: "tomorrow",
    yesterday: "yesterday",
    past: "{0} ago",
    future: "in {0}",
    units: { second: ["second", "seconds"], minute: ["minute", "minutes"], hour: ["hour", "hours"], day: ["day", "days"], week: ["week", "weeks"], month: ["month", "months"], year: ["year", "years"] },
    auto: {
      "week:-1": "last week",
      "week:0": "this week",
      "week:1": "next week",
      "month:-1": "last month",
      "month:0": "this month",
      "month:1": "next month",
      "year:-1": "last year",
      "year:0": "this year",
      "year:1": "next year",
    },
  },
  de: {
    now: "jetzt",
    today: "heute",
    tomorrow: "morgen",
    yesterday: "gestern",
    past: "vor {0}",
    future: "in {0}",
    units: { second: ["Sekunde", "Sekunden"], minute: ["Minute", "Minuten"], hour: ["Stunde", "Stunden"], day: ["Tag", "Tagen"], week: ["Woche", "Wochen"], month: ["Monat", "Monaten"], year: ["Jahr", "Jahren"] },
    auto: { "month:-1": "letzten Monat", "year:-1": "letztes Jahr" },
  },
  fr: {
    now: "maintenant",
    today: "aujourd’hui",
    tomorrow: "demain",
    yesterday: "hier",
    past: "il y a {0}",
    future: "dans {0}",
    units: { second: ["seconde", "secondes"], minute: ["minute", "minutes"], hour: ["heure", "heures"], day: ["jour", "jours"], week: ["semaine", "semaines"], month: ["mois", "mois"], year: ["an", "ans"] },
    auto: { "month:-1": "le mois dernier", "year:-1": "l’année dernière" },
  },
  es: {
    now: "ahora",
    today: "hoy",
    tomorrow: "mañana",
    yesterday: "ayer",
    past: "hace {0}",
    future: "dentro de {0}",
    units: { second: ["segundo", "segundos"], minute: ["minuto", "minutos"], hour: ["hora", "horas"], day: ["día", "días"], week: ["semana", "semanas"], month: ["mes", "meses"], year: ["año", "años"] },
    auto: { "month:-1": "el mes pasado", "year:-1": "el año pasado" },
  },
  it: {
    now: "ora",
    today: "oggi",
    tomorrow: "domani",
    yesterday: "ieri",
    past: "{0} fa",
    future: "tra {0}",
    units: { second: ["secondo", "secondi"], minute: ["minuto", "minuti"], hour: ["ora", "ore"], day: ["giorno", "giorni"], week: ["settimana", "settimane"], month: ["mese", "mesi"], year: ["anno", "anni"] },
    auto: { "month:-1": "mese scorso", "year:-1": "anno scorso" },
  },
  nl: {
    now: "nu",
    today: "vandaag",
    tomorrow: "morgen",
    yesterday: "gisteren",
    past: "{0} geleden",
    future: "over {0}",
    units: { second: ["seconde", "seconden"], minute: ["minuut", "minuten"], hour: ["uur", "uur"], day: ["dag", "dagen"], week: ["week", "weken"], month: ["maand", "maanden"], year: ["jaar", "jaar"] },
    auto: { "month:-1": "vorige maand", "year:-1": "vorig jaar" },
  },
  pt: {
    now: "agora",
    today: "hoje",
    tomorrow: "amanhã",
    yesterday: "ontem",
    past: "há {0}",
    future: "em {0}",
    units: { second: ["segundo", "segundos"], minute: ["minuto", "minutos"], hour: ["hora", "horas"], day: ["dia", "dias"], week: ["semana", "semanas"], month: ["mês", "meses"], year: ["ano", "anos"] },
    auto: { "month:-1": "mês passado", "year:-1": "ano passado" },
  },
  sv: {
    now: "nu",
    today: "i dag",
    tomorrow: "i morgon",
    yesterday: "i går",
    past: "för {0} sedan",
    future: "om {0}",
    units: { second: ["sekund", "sekunder"], minute: ["minut", "minuter"], hour: ["timme", "timmar"], day: ["dag", "dagar"], week: ["vecka", "veckor"], month: ["månad", "månader"], year: ["år", "år"] },
    auto: { "month:-1": "förra månaden", "year:-1": "förra året" },
  },
  da: {
    now: "nu",
    today: "i dag",
    tomorrow: "i morgen",
    yesterday: "i går",
    past: "for {0} siden",
    future: "om {0}",
    units: { second: ["sekund", "sekunder"], minute: ["minut", "minutter"], hour: ["time", "timer"], day: ["dag", "dage"], week: ["uge", "uger"], month: ["måned", "måneder"], year: ["år", "år"] },
    auto: { "month:-1": "sidste måned", "year:-1": "sidste år" },
  },
  nb: {
    now: "nå",
    today: "i dag",
    tomorrow: "i morgen",
    yesterday: "i går",
    past: "for {0} siden",
    future: "om {0}",
    units: { second: ["sekund", "sekunder"], minute: ["minutt", "minutter"], hour: ["time", "timer"], day: ["døgn", "døgn"], week: ["uke", "uker"], month: ["måned", "måneder"], year: ["år", "år"] },
    auto: { "month:-1": "forrige måned", "year:-1": "i fjor" },
  },
};
WORDS.no = WORDS.nb!;

const intl = Intl as unknown as { RelativeTimeFormat?: unknown };
const needsPolyfill = typeof intl.RelativeTimeFormat === "undefined";

/**
 * Languages whose relative words this polyfill knows, or null when the runtime
 * has its own Intl.RelativeTimeFormat (every language is covered then).
 */
export const RELATIVE_TIME_LANGUAGES: readonly string[] | null = needsPolyfill ? Object.keys(WORDS) : null;

let systemLanguage: string | undefined;
/** The system language ("de"). Read on first use: constructing an Intl formatter is not free. */
function language(locale: string | string[] | undefined): string {
  const tag = Array.isArray(locale) ? locale[0] : locale;
  if (tag) return tag.split(/[-_]/)[0]!.toLowerCase();
  if (systemLanguage === undefined) {
    try {
      systemLanguage = new Intl.DateTimeFormat().resolvedOptions().locale.split(/[-_]/)[0]!.toLowerCase();
    } catch {
      systemLanguage = "en";
    }
  }
  return systemLanguage;
}

if (needsPolyfill) {
  class RelativeTimeFormat {
    private numeric: "auto" | "always";
    private lang: string;
    private words: RelativeWords;
    constructor(locale?: string | string[], opts?: { numeric?: "auto" | "always" }) {
      this.numeric = opts?.numeric ?? "always";
      const lang = language(locale);
      this.lang = WORDS[lang] ? lang : "en";
      this.words = WORDS[this.lang]!;
    }
    format(value: number, unitIn: string): string {
      const w = this.words;
      let unit = unitIn.replace(/s$/, "") as RtfUnit;
      if (unit === "quarter") {
        unit = "month";
        value *= 3;
      }
      if (this.numeric === "auto") {
        if (unit === "second" && value === 0) return w.now;
        if (unit === "day" && value === 0) return w.today;
        if (unit === "day" && value === 1) return w.tomorrow;
        if (unit === "day" && value === -1) return w.yesterday;
        const word = w.auto?.[`${unit}:${value}`];
        if (word) return word;
      }
      const abs = Math.abs(value);
      const names = w.units[unit as Exclude<RtfUnit, "quarter">] ?? w.units.day;
      const amount = `${abs} ${names[abs === 1 ? 0 : 1]}`;
      return (value < 0 || Object.is(value, -0) ? w.past : w.future).replace("{0}", amount);
    }
    formatToParts(value: number, unit: string) {
      return [{ type: "literal", value: this.format(value, unit) }];
    }
    resolvedOptions() {
      return { locale: this.lang, numeric: this.numeric, style: "long", numberingSystem: "latn" };
    }
    static supportedLocalesOf(locales?: string | string[]) {
      const list = locales === undefined ? [] : Array.isArray(locales) ? locales : [locales];
      return list.filter((l) => !!WORDS[l.split(/[-_]/)[0]!.toLowerCase()]);
    }
  }
  intl.RelativeTimeFormat = RelativeTimeFormat;
}
