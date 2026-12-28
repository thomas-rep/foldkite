// SPDX-License-Identifier: GPL-3.0-only

// Which photos the page knows, in the order they arrived or were taken.
//
// The state holds only the latest arrivals. The others are fetched page by page
// when the user gets there.

import { app, model } from "./model.js";

const orderSetting = "photoOrder";

const placeOf = photo => (photo.root ?? "") + "|" + photo.path;

/** Each photo once, although it may have been received again, perhaps with another key. */
function unique(photos) {
  const latest = new Map();
  for (const photo of photos) {
    const place = placeOf(photo);
    if (!(latest.get(place)?.at >= photo.at)) latest.set(place, photo);
  }
  return photos.filter(photo => latest.get(placeOf(photo)) === photo);
}

async function fetchPage(parameters) {
  const { folder } = model.state;
  const response = await fetch("/photos?" + new URLSearchParams(parameters));
  if (!response.ok) throw new Error(response.statusText);
  const page = await response.json();
  if (model.state.folder !== folder) throw new Error("the folder has changed");
  return page;
}

/** By arrival. Photos have positions, counted from the first one ever received. */
class ByArrival {
  older = []; // the photos between the positions bottom and top
  top = 0;
  bottom = 0;

  dateOf(photo) { return photo.at; }

  reset(state) {
    this.older = [];
    this.top = this.bottom = state.older;
  }

  follow(state, previous) {
    if (state.older <= this.top) return;
    const current = new Set(state.photos.map(photo => photo.key));
    const oldest = state.photos.at(-1)?.at ?? Infinity;
    const isContinuous = previous.photos.some(photo => current.has(photo.key));
    // One that is missing although it is not older has been deleted.
    this.older.unshift(...previous.photos.filter(photo => !current.has(photo.key) && photo.at <= oldest));
    if (!isContinuous) this.fillGap(state.older, this.top);
    this.top = state.older;
  }

  /** Fetches what arrived while the page did not ask, for example in standby. */
  async fillGap(from, to) {
    const found = [];
    try {
      while (from > to) {
        const page = await fetchPage({ before: from });
        found.push(...page.photos);
        from = page.older;
      }
    } catch { return; }
    const newest = found[0]?.at ?? 0;
    const place = this.older.findIndex(photo => photo.at <= newest);
    this.older.splice(place < 0 ? this.older.length : place, 0, ...found);
    this.older.sort((a, b) => b.at - a.at);
    app.render();
  }

  list(state) { return unique([...state.photos, ...this.older]); }

  hasMore() { return this.bottom > 0; }

  async load() {
    const page = await fetchPage({ before: this.bottom });
    this.older.push(...page.photos);
    this.bottom = page.older;
  }

  forget(gone) { this.older = this.older.filter(photo => !gone.has(photo.key)); }
}

/** By the date taken. New arrivals can belong anywhere. */
class ByTaken {
  photos = new Map(); // by key; everything down to the place next
  next = ""; // where the following page starts
  isComplete = false;

  dateOf(photo) { return photo.taken; }

  reset() {
    this.photos.clear();
    this.next = "";
    this.isComplete = false;
  }

  follow(state, previous) {
    const current = new Set(state.photos.map(photo => photo.key));
    const oldest = state.photos.at(-1)?.at ?? Infinity;
    if (previous.photos.length && !previous.photos.some(photo => current.has(photo.key))) return this.reset(); // too much has happened
    for (const { key, at } of previous.photos) if (!current.has(key) && at > oldest) this.photos.delete(key);
    for (const photo of state.photos) if (this.isLoaded(photo)) this.photos.set(photo.key, photo);
  }

  /** Whether a photo belongs to the part that has been fetched. The rest comes with its page. */
  isLoaded(photo) {
    if (this.isComplete) return true;
    if (!this.next) return false;
    const end = this.next.indexOf("_"), at = Number(this.next.slice(0, end));
    return photo.taken > at || (photo.taken === at && photo.key >= this.next.slice(end + 1));
  }

  list() {
    return unique([...this.photos.values()]).sort((a, b) => b.taken - a.taken || (a.key < b.key ? 1 : -1));
  }

  hasMore() { return !this.isComplete; }

  async load() {
    const { next } = this;
    const page = await fetchPage({ by: "taken", before: next });
    if (this.next !== next) return; // reset in the meantime
    for (const photo of page.photos) this.photos.set(photo.key, photo);
    this.next = page.next;
    this.isComplete = !page.next;
  }

  forget(gone) { for (const key of gone) this.photos.delete(key); }
}

const orders = { arrival: new ByArrival(), taken: new ByTaken() };
let order = localStorage.getItem(orderSetting) === "taken" ? "taken" : "arrival";
let previous = null; // the state before this one
let isLoading = false;

export const currentOrder = () => order;

export function chooseOrder(name) {
  order = name;
  localStorage.setItem(orderSetting, name);
  orders[order].reset(model.state);
}

/** The day a photo is listed under. */
export const dateOf = photo => orders[order].dateOf(photo);

/** Returns all photos known to the page, newest first. */
export function photosOf(state) {
  if (state !== previous) {
    // Without new arrivals, more photos mean that the user has put some back, and
    // none at all that they are gone. Either is probably true of the others too.
    const isMoved = previous?.older === state.older && previous.photoCount === state.photoCount &&
      (previous.photos.length < state.photos.length || (previous.photos.length > 0 && !state.photos.length));
    if (previous?.folder !== state.folder || isMoved) orders[order].reset(state);
    else orders[order].follow(state, previous);
    previous = state;
  }
  return orders[order].list(state);
}

export const hasMore = () => orders[order].hasMore();

/** Fetches the next page. After a failure it is tried again with the next state. */
export async function loadMore() {
  if (isLoading) return;
  isLoading = true;
  try {
    await orders[order].load();
  } catch {
    return;
  } finally {
    isLoading = false;
  }
  app.render();
}

/** Fetches all that is left, without drawing it. Returns whether that worked. */
export async function loadAll() {
  while (hasMore()) {
    if (isLoading) { // a page the user has scrolled to
      await new Promise(resolve => setTimeout(resolve, 50));
      continue;
    }
    isLoading = true;
    try {
      await orders[order].load();
    } catch {
      return false;
    } finally {
      isLoading = false;
    }
  }
  return true;
}

/** Leaves out photos that have been deleted or moved. */
export function forget(keys) { orders[order].forget(new Set(keys)); }
