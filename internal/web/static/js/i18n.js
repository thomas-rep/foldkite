// SPDX-License-Identifier: GPL-3.0-only

// Texts, numbers and dates in the user's language. The texts are in internal/i18n.

let language = "en";
let messages = {};

/** Loads the texts and fills in those that are part of index.html. */
export async function loadLanguage() {
  ({ language, messages } = await (await fetch("/messages.json")).json());
  document.documentElement.lang = language;
  for (const e of document.querySelectorAll("[data-i18n]")) e.textContent = t(e.dataset.i18n);
  for (const attribute of ["aria-label", "alt"]) {
    for (const e of document.querySelectorAll(`[data-i18n-${attribute}]`)) {
      e.setAttribute(attribute, t(e.getAttribute("data-i18n-" + attribute)));
    }
  }
}

export const currentLanguage = () => language;

/**
 * Returns a text. {name} is replaced by args.name; the number n also chooses
 * between the singular and the plural.
 */
export function t(key, args = {}) {
  let message = messages[key];
  if (message === undefined) return key;
  if (typeof message === "object") {
    message = message[new Intl.PluralRules(language).select(args.n)] ?? message.other;
  }
  return message.replace(/\{(\w+)\}/g, (placeholder, name) => {
    const value = args[name];
    if (value === undefined) return placeholder;
    return typeof value === "number" ? formatNumber(value) : value;
  });
}

export const formatNumber = n => n.toLocaleString(language);

export function formatSize(bytes) {
  if (bytes < 1e6) return Math.ceil(bytes / 1e3) + " KB";
  if (bytes < 1e9) return (bytes / 1e6).toFixed(1) + " MB";
  return (bytes / 1e9).toFixed(bytes < 1e11 ? 1 : 0) + " GB";
}

export const formatPercent = part => Math.floor(part * 100) + "%";

export const formatTime = ms =>
  new Date(ms).toLocaleTimeString(language, { timeStyle: "short" });

/** "Today", "Yesterday" or a date, with the year if it is not this one. */
export function formatDay(ms) {
  const day = new Date(ms), now = new Date();
  const midnight = d => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const daysAgo = Math.round((midnight(now) - midnight(day)) / 864e5);
  if (daysAgo <= 0) return t("today");
  if (daysAgo === 1) return t("yesterday");
  const year = day.getFullYear() === now.getFullYear() ? undefined : "numeric";
  return day.toLocaleDateString(language, { year, month: "long", day: "numeric" });
}

/** "A, B and C" */
export const formatList = items => new Intl.ListFormat(language).format(items);

/** Joins details such as size and time, leaving out empty ones. */
export const joined = (...parts) => parts.filter(Boolean).join(t("join"));

export const capitalized = text => text.charAt(0).toLocaleUpperCase(language) + text.slice(1);
