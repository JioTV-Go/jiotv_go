/**
 * @jest-environment jsdom
 */
const { readFileSync } = require("node:fs");

// Regression: with a mouse pointer resting over the channel rows, arrow-key
// navigation scrolled tiles under the pointer and the browser re-fired hover,
// so a second tile lit up (and took over the hero) next to the focused one.
// remote.js now marks <html> with .tv-keys while keys are driving, until the
// pointer genuinely moves.
describe("remote navigation pauses hover while keys drive", () => {
  const root = document.documentElement;

  beforeEach(() => {
    root.classList.remove("tv-keys");
    document.body.innerHTML = '<a id="one" href="/play/1">One</a><a id="two" href="/play/2">Two</a>';
    const rects = {
      one: { left: 0, top: 0, width: 200, height: 120 },
      two: { left: 220, top: 0, width: 200, height: 120 },
    };
    for (const [id, rect] of Object.entries(rects)) {
      const el = document.getElementById(id);
      el.getBoundingClientRect = () => ({ ...rect, right: rect.left + rect.width, bottom: rect.top + rect.height });
      el.scrollIntoView = jest.fn();
    }
    window.eval(readFileSync("static/internal/remote.js", "utf8"));
  });

  const arrowRight = () =>
    document.activeElement.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", bubbles: true, cancelable: true }));
  const pointerAt = (x, y) => document.dispatchEvent(new MouseEvent("mousemove", { clientX: x, clientY: y, bubbles: true }));

  test("marks key navigation, ignores a stationary pointer, clears on real movement", () => {
    pointerAt(300, 50); // pointer resting over the rows
    document.getElementById("one").focus();

    arrowRight();
    expect(document.activeElement.id).toBe("two");
    expect(root.classList.contains("tv-keys")).toBe(true);

    pointerAt(300, 50); // re-fired at the same spot after scrolling
    expect(root.classList.contains("tv-keys")).toBe(true);

    pointerAt(320, 60); // the user actually moved the mouse
    expect(root.classList.contains("tv-keys")).toBe(false);
  });
});
