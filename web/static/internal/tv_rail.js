// tv_rail.js — previous/next arrows on horizontal channel rows.
//
// Rows hide their scrollbars, as on a TV. Remotes and keyboards move with
// the arrow keys (remote.js); for mouse users each .tv-rail gets two arrow
// controls that appear on hover and page the row sideways. They are plain
// divs, not buttons, so remote.js never treats them as focus targets.
(function () {
  if (window.__tvRailRegistered) return;
  window.__tvRailRegistered = true;

  const SVG_NS = "http://www.w3.org/2000/svg";
  const PATHS = {
    prev: "M15.75 19.5 8.25 12l7.5-7.5",
    next: "m8.25 4.5 7.5 7.5-7.5 7.5",
  };

  function makeArrow(direction, rail) {
    const arrow = document.createElement("div");
    arrow.className = `tv-rail-arrow tv-rail-arrow-${direction}`;
    arrow.setAttribute("aria-hidden", "true");

    const svg = document.createElementNS(SVG_NS, "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("fill", "none");
    svg.setAttribute("stroke", "currentColor");
    svg.setAttribute("stroke-width", "2.5");
    const path = document.createElementNS(SVG_NS, "path");
    path.setAttribute("stroke-linecap", "round");
    path.setAttribute("stroke-linejoin", "round");
    path.setAttribute("d", PATHS[direction]);
    svg.appendChild(path);
    arrow.appendChild(svg);

    arrow.addEventListener("click", () => {
      const step = Math.max(rail.clientWidth * 0.8, 200);
      rail.scrollBy({ left: direction === "next" ? step : -step, behavior: "smooth" });
    });
    return arrow;
  }

  function attach(rail) {
    if (rail.dataset.tvArrows) return;
    rail.dataset.tvArrows = "1";

    const wrap = document.createElement("div");
    wrap.className = "tv-rail-wrap";
    rail.before(wrap);
    wrap.appendChild(rail);

    const prev = makeArrow("prev", rail);
    const next = makeArrow("next", rail);
    wrap.append(prev, next);

    // Hide an arrow when there is nothing further to scroll that way.
    const update = () => {
      const max = rail.scrollWidth - rail.clientWidth - 2;
      prev.hidden = rail.scrollLeft <= 2;
      next.hidden = rail.scrollLeft >= max;
    };
    rail.addEventListener("scroll", update, { passive: true });
    if (typeof ResizeObserver === "function") new ResizeObserver(update).observe(rail);
    // Cards move in and out (favourites, similar channels loading later).
    if (typeof MutationObserver === "function") new MutationObserver(update).observe(rail, { childList: true });
    update();
  }

  function attachAll() {
    document.querySelectorAll(".tv-rail").forEach(attach);
  }

  attachAll();
  document.addEventListener("DOMContentLoaded", attachAll);
  window.tvRail = { attach, attachAll };
})();
