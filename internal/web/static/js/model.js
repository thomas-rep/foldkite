// SPDX-License-Identifier: GPL-3.0-only

// What the page knows. main.js asks the program for a new state every second or
// two and draws it; the other modules only read it.

export const model = {
  /** The latest answer to /state; see windowState in internal/server/window.go. */
  state: null,
  /** "photos", "files", "outbox" or "texts" */
  page: "photos",
};

/** Set by main.js, so that the other modules need not import it. */
export const app = {
  /** Draws the page again. */
  render() {},
  /** Asks for a new state, then draws. */
  async refresh() {},
};

export const isWaiting = target => target.state === "waiting";
export const isOnline = id => model.state.phones.some(phone => phone.id === id && phone.online);
/** Whether a phone is there to take a file. Otherwise the file waits for it. */
export const isSending = target => isWaiting(target) && isOnline(target.id);
export const isDelivered = file => file.old || (file.to.length > 0 && file.to.every(target => target.state === "done"));
export const baseName = path => path.slice(path.lastIndexOf("/") + 1);
