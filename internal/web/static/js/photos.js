// SPDX-License-Identifier: GPL-3.0-only

// The wall of received photos.

import { $, element, keepFocus, withIcon } from "./dom.js";
import { setUpDragging } from "./export.js";
import { openReceived } from "./host.js";
import { formatDay, formatPercent, formatSize, joined, t } from "./i18n.js";
import { app, baseName, model } from "./model.js";
import { sender } from "./phones.js";
import { checkFor, dayHeading, isPicked, isSelecting, pick, pickedIds, renderSelection } from "./selection.js";
import { chooseOrder, currentOrder, dateOf, forget, hasMore, loadMore, photosOf } from "./timeline.js";

const loadAhead = 1200; // pixels below the visible part

const tiles = new Map(); // by the key of the photo
let layout = "";
const started = Date.now();

/** Gets more photos when the end of the wall comes near. */
function loadAtEnd() {
  const wall = $("wall");
  if (!hasMore() || model.page !== "photos") return;
  if (wall.hidden || wall.scrollHeight - wall.scrollTop - wall.clientHeight <= loadAhead) loadMore();
}

// Tiles

function addCaption(parent, title, name) {
  const caption = element("div", "cap");
  caption.append(element("b", "", title), element("span", "", name));
  parent.append(caption);
}

/** A tile starts as a photo still arriving and turns into the photo when it is done. */
function arrivingTile(upload) {
  let tile = tiles.get(upload.key);
  if (!tile) {
    tile = element("div", "tile wait");
    tile.append(element("div", "fill"));
    addCaption(tile, "", upload.name);
    tiles.set(upload.key, tile);
  }
  const part = upload.size ? Math.min(1, upload.offset / upload.size) : 0;
  tile.firstChild.style.transform = `scaleY(${part})`;
  tile.querySelector("b").textContent = formatPercent(part);
  return tile;
}

function receivedTile(photo) {
  const old = tiles.get(photo.key);
  if (old && !old.classList.contains("wait")) return old;
  const name = baseName(photo.path);
  const tile = element("div", "tile");
  tile.dataset.key = photo.key;
  const view = element("button", "view");
  view.title = joined(name, formatSize(photo.size), sender(photo));
  view.setAttribute("aria-label", name);
  view.onclick = event => {
    if (isSelecting() || event.ctrlKey || event.shiftKey) pick(photo.key, event.shiftKey);
    else open(photo.key);
  };
  view.oncontextmenu = () => open(photo.key, { reveal: true });
  if (photo.kind === "file") showType(view, name);
  else showPicture(view, photo, name);
  tile.append(view, checkFor(photo.key, name));
  tiles.set(photo.key, tile);
  return tile;
}

async function open(key, options) {
  const response = await openReceived(key, options);
  if (response.status !== 404) return;
  forget([key]); // deleted or moved in the meantime
  app.refresh();
}

function showPicture(view, photo, name) {
  const image = element("img");
  if (photo.at > started) developWhenLoaded(view, image, name);
  image.alt = "";
  image.loading = "lazy";
  image.decoding = "async";
  image.onerror = () => showType(view, name); // Windows cannot decode it
  image.src = "/thumb/" + photo.key;
  view.append(image);
  if (photo.kind === "video") view.append(withIcon(element("div", "play"), "play"));
}

/**
 * Windows takes a moment to make the thumbnail of a new photo. Until then the tile
 * looks as it did when the last byte arrived, and then the photo appears on it.
 */
function developWhenLoaded(view, image, name) {
  const fill = element("div", "fill");
  view.append(fill);
  addCaption(view, formatPercent(1), name); // the picture covers it only once it is there
  image.onload = async () => {
    view.querySelector(".cap").remove();
    image.className = "new";
    await Promise.allSettled(image.getAnimations().map(animation => animation.finished));
    fill.remove();
  };
}

function showType(view, name) {
  view.replaceChildren();
  const type = name.includes(".") ? name.split(".").pop().toUpperCase().slice(0, 5) : t("kind.other");
  addCaption(view, type, name);
}

// The wall

function groupByDay(photos) {
  const groups = new Map(); // by midnight, because writing out a date takes long
  for (const photo of photos) {
    const midnight = new Date(dateOf(photo)).setHours(0, 0, 0, 0);
    if (!groups.has(midnight)) groups.set(midnight, []);
    groups.get(midnight).push(photo);
  }
  return [...groups].map(([midnight, list]) => ({ title: formatDay(midnight), photos: list }));
}

function drawWall(groups, arriving) {
  if (arriving.length) {
    // What is arriving may belong to any day, if the wall is sorted by the date taken.
    const title = t(currentOrder() === "taken" ? "file.receiving" : "today");
    if (groups[0]?.title !== title) groups.unshift({ title, photos: [] });
    groups[0].arriving = arriving;
  }
  const wall = $("wall"), scrolled = wall.scrollTop;
  keepFocus(wall, () => wall.replaceChildren(...groups.flatMap(({ title, photos, arriving = [] }) => {
    const grid = element("div", "grid");
    grid.append(...arriving.map(arrivingTile), ...photos.map(receivedTile));
    return [dayHeading(title, photos.map(photo => photo.key)), grid];
  })));
  wall.scrollTop = scrolled;
}

/** Draws the wall and returns whether there is anything on it. */
export function renderPhotos(state) {
  const photos = photosOf(state);
  const received = new Set(photos.map(photo => photo.key));
  const arriving = state.active.filter(upload => !upload.file && !received.has(upload.key));
  arriving.forEach(arrivingTile); // shows the progress
  const groups = groupByDay(photos);
  // Touch the page only if something was added or removed.
  const next = JSON.stringify([currentOrder(), groups.map(group => group.title), arriving.map(upload => upload.key), [...received]]);
  if (next !== layout) {
    layout = next;
    drawWall(groups, arriving);
    const kept = new Set([...received, ...arriving.map(upload => upload.key)]);
    for (const key of tiles.keys()) if (!kept.has(key)) tiles.delete(key);
  }
  renderSelection(photos.map(photo => ({ id: photo.key, name: baseName(photo.path) })));
  requestAnimationFrame(loadAtEnd);
  return photos.length + arriving.length > 0 || (state.photos.length > 0 && hasMore());
}

export function setUpPhotos() {
  $("wall").onscroll = loadAtEnd;
  setUpDragging($("wall"), target => {
    const key = target.closest(".view")?.parentElement.dataset.key;
    return key && { ids: isPicked(key) ? pickedIds() : [key] };
  });
  $("order").value = currentOrder();
  $("order").onchange = event => {
    chooseOrder(event.target.value);
    event.target.blur();
    app.render();
    $("wall").scrollTop = 0;
  };
}
