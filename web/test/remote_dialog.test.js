/**
 * @jest-environment jsdom
 */
const { readFileSync } = require("node:fs");

// Regression: a closed dialog's controls (e.g. the Filters chips, which sit
// over the channel rows) were treated as navigation targets. Focusing them
// fails in a browser, so arrow keys appeared to do nothing.
describe("remote navigation ignores closed dialogs", () => {
  beforeEach(() => {
    document.body.innerHTML = `
      <a id="card" href="/play/1">One</a>
      <dialog id="filters"><label><input id="chip" type="checkbox"> Hindi</label></dialog>
      <a id="next" href="/play/2">Two</a>`;
    const rects = {
      card: { left: 0, top: 100, width: 200, height: 120 },
      chip: { left: 205, top: 150, width: 20, height: 20 },
      next: { left: 220, top: 100, width: 200, height: 120 },
    };
    for (const [id, rect] of Object.entries(rects)) {
      const el = document.getElementById(id);
      el.getBoundingClientRect = () => ({ ...rect, right: rect.left + rect.width, bottom: rect.top + rect.height });
      el.scrollIntoView = jest.fn();
    }
    window.eval(readFileSync("static/internal/remote.js", "utf8"));
  });

  test("moves to the next card instead of a control in a closed dialog", () => {
    const card = document.getElementById("card");
    card.focus();
    card.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", bubbles: true, cancelable: true }));
    expect(document.activeElement).toBe(document.getElementById("next"));
  });
});
