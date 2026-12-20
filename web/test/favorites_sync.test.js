/**
 * @jest-environment jsdom
 */
const { readFileSync } = require("node:fs");

const UTILS = readFileSync("static/internal/utils.js", "utf8");
const CHANNELS = readFileSync("static/internal/channels.js", "utf8");

const card = (id, name) => `
  <a class="card" href="/play/${id}" data-channel-id="${id}" data-channel-name="${name}">
    <button class="favorite-btn" id="favorite-btn-${id}" aria-label="Add ${name} to favourites"></button>
    <svg id="star-icon-${id}"></svg><svg id="x-icon-${id}" class="hidden"></svg>
  </a>`;

function setup({ local, server, serverDown = false }) {
  document.body.innerHTML = `
    <button id="portexe-search-button"></button>
    <select id="portexe-quality-select"><option value="auto">auto</option></select>
    <section id="favorite-channels-section" style="display: none"><div id="favorite-channels-container"></div></section>
    <div id="original-channels-grid">${card("143", "Alpha")}${card("144", "Beta")}</div>`;
  localStorage.clear();
  if (local) localStorage.setItem("favoriteChannels", JSON.stringify(local));
  global.fetch = jest.fn((url, options = {}) => {
    if (serverDown) return Promise.reject(new Error("offline"));
    const body = options.method === "POST" ? { result: JSON.parse(options.body).result, saved: true } : server;
    return Promise.resolve({ ok: true, json: () => Promise.resolve(body) });
  });
  window.eval(UTILS);
  window.eval(CHANNELS);
}

const favorites = () => JSON.parse(localStorage.getItem("favoriteChannels"));
const posts = () => fetch.mock.calls.filter(([, options]) => options && options.method === "POST");
const inFavoritesRow = (id) =>
  Boolean(document.querySelector(`#favorite-channels-container [data-channel-id="${id}"]`));

describe("favourites are saved on the server", () => {
  test("uploads the favourites this browser kept locally when the server has none yet", async () => {
    setup({ local: ["143"], server: { result: [], saved: false } });
    await window.syncFavoritesFromServer();
    expect(posts()).toHaveLength(1);
    expect(JSON.parse(posts()[0][1].body)).toEqual({ result: ["143"] });
  });

  test("the server's list wins on load and the rows follow it", async () => {
    setup({ local: ["143"], server: { result: ["144"], saved: true } });
    window.displayFavoriteChannels();
    expect(inFavoritesRow("143")).toBe(true);

    await window.syncFavoritesFromServer();
    expect(favorites()).toEqual(["144"]);
    expect(inFavoritesRow("144")).toBe(true);
    expect(inFavoritesRow("143")).toBe(false);
    expect(posts()).toHaveLength(0); // nothing to upload
  });

  test("starring a channel saves it to the server and updates the button", () => {
    setup({ local: [], server: { result: [], saved: true } });
    window.toggleFavorite("143");
    expect(favorites()).toEqual(["143"]);
    expect(JSON.parse(posts()[0][1].body)).toEqual({ result: ["143"] });
    const button = document.getElementById("favorite-btn-143");
    expect(button.getAttribute("aria-pressed")).toBe("true");
    expect(button.getAttribute("aria-label")).toBe("Remove Alpha from favourites");
  });

  test("keeps the local favourites when the server cannot be reached", async () => {
    setup({ local: ["144"], serverDown: true });
    await window.syncFavoritesFromServer();
    expect(favorites()).toEqual(["144"]);
  });
});
