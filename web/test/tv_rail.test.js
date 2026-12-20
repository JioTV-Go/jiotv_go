/**
 * @jest-environment jsdom
 */
const { readFileSync } = require("node:fs");

// jsdom has no layout: give the rail a fixed size and scroll range.
function sizeRail(rail, { clientWidth, scrollWidth, scrollLeft = 0 }) {
  Object.defineProperty(rail, "clientWidth", { configurable: true, value: clientWidth });
  Object.defineProperty(rail, "scrollWidth", { configurable: true, value: scrollWidth });
  rail.scrollLeft = scrollLeft;
}

describe("tv_rail.js row arrows", () => {
  let rail;

  beforeEach(() => {
    document.body.innerHTML = `
      <section class="tv-row">
        <h2 class="tv-row-title">Movies</h2>
        <div class="tv-rail"><a class="card" href="/play/1">One</a><a class="card" href="/play/2">Two</a></div>
      </section>`;
    rail = document.querySelector(".tv-rail");
    sizeRail(rail, { clientWidth: 1000, scrollWidth: 3000 });
    rail.scrollBy = jest.fn();
    delete window.__tvRailRegistered;
    window.eval(readFileSync("static/internal/tv_rail.js", "utf8"));
  });

  test("wraps the rail and adds prev/next arrows that are not focus targets", () => {
    const wrap = rail.parentElement;
    expect(wrap.classList.contains("tv-rail-wrap")).toBe(true);
    const arrows = wrap.querySelectorAll(".tv-rail-arrow");
    expect(arrows).toHaveLength(2);
    arrows.forEach((arrow) => {
      expect(arrow.tagName).toBe("DIV");
      expect(arrow.hasAttribute("tabindex")).toBe(false);
      expect(arrow.getAttribute("aria-hidden")).toBe("true");
    });
  });

  test("hides the arrow for a direction with nothing left to scroll", () => {
    const prev = document.querySelector(".tv-rail-arrow-prev");
    const next = document.querySelector(".tv-rail-arrow-next");
    expect(prev.hidden).toBe(true);
    expect(next.hidden).toBe(false);

    rail.scrollLeft = 2000; // at the end: 3000 - 1000
    rail.dispatchEvent(new Event("scroll"));
    expect(prev.hidden).toBe(false);
    expect(next.hidden).toBe(true);
  });

  test("pages the rail sideways by most of its width", () => {
    document.querySelector(".tv-rail-arrow-next").click();
    expect(rail.scrollBy).toHaveBeenLastCalledWith({ left: 800, behavior: "smooth" });
    document.querySelector(".tv-rail-arrow-prev").click();
    expect(rail.scrollBy).toHaveBeenLastCalledWith({ left: -800, behavior: "smooth" });
  });

  test("attaches only once per rail", () => {
    window.tvRail.attachAll();
    expect(document.querySelectorAll(".tv-rail-wrap")).toHaveLength(1);
    expect(document.querySelectorAll(".tv-rail-arrow")).toHaveLength(2);
  });
});
