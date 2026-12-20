/**
 * @jest-environment jsdom
 */
const { readFileSync } = require("node:fs");

// Regression: the remote's Back key only worked on pages with a player
// frame; the catch-up and premium pages have a top-bar Back button but no
// player, so Back did nothing there.
describe("remote Back key uses the top bar's Back button", () => {
  test("presses [data-tv-back] on a page without a player", () => {
    document.body.innerHTML = '<button data-tv-back>Back</button><a href="/catchup/play/1">Show</a>';
    const back = document.querySelector("[data-tv-back]");
    const clicked = jest.fn();
    back.addEventListener("click", clicked);
    window.eval(readFileSync("static/internal/remote.js", "utf8"));

    const event = new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true });
    document.body.dispatchEvent(event);
    expect(clicked).toHaveBeenCalledTimes(1);
    expect(event.defaultPrevented).toBe(true);
  });
});
