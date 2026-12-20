/**
 * @jest-environment jsdom
 */
const { readFileSync } = require("node:fs");

const SOURCE = readFileSync("static/internal/tv_select.js", "utf8");

function setup(value = "auto") {
  document.body.innerHTML = `
    <div class="tv-topbar-center">
      <select id="portexe-quality-select" class="tv-pill" onchange="window.qualityChanged(this.value)"
              data-tv-select="Quality" data-order="auto,high,medium,low">
        <option value="auto" data-name="Auto" data-hint="Adjusts to your connection">Quality (Auto)</option>
        <option value="high" data-name="High" data-hint="Best picture">High</option>
        <option value="low" data-name="Low" data-hint="Saves data">Low</option>
        <option value="medium" data-name="Medium" data-hint="Balanced">Medium</option>
      </select>
    </div>
    <button id="elsewhere">Elsewhere</button>`;
  const select = document.getElementById("portexe-quality-select");
  select.value = value; // e.g. restored by channels.js before enhancement
  window.qualityChanged = jest.fn();
  delete window.__tvSelectRegistered;
  window.eval(SOURCE);
  const wrap = document.querySelector(".tv-select");
  return {
    select,
    wrap,
    button: wrap.querySelector(".tv-select-button"),
    menu: wrap.querySelector(".tv-select-menu"),
    options: () => Array.from(wrap.querySelectorAll(".tv-select-option")),
  };
}

const key = (target, k) => {
  const event = new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true });
  target.dispatchEvent(event);
  return event;
};

describe("tv_select.js themed dropdown", () => {
  test("replaces the select with a labelled pill and an ordered menu", () => {
    const ui = setup("medium");
    expect(ui.select.hidden).toBe(true);
    expect(ui.button.textContent).toBe("Quality: Medium");
    expect(ui.menu.hidden).toBe(true);
    expect(ui.options().map((o) => o.dataset.value)).toEqual(["auto", "high", "medium", "low"]);
    expect(ui.options()[0].textContent).toContain("Adjusts to your connection");
    expect(ui.options()[2].getAttribute("aria-selected")).toBe("true");
  });

  test("opens on click, focusing the current choice", () => {
    const ui = setup("high");
    ui.button.click();
    expect(ui.menu.hidden).toBe(false);
    expect(ui.button.getAttribute("aria-expanded")).toBe("true");
    expect(document.activeElement.dataset.value).toBe("high");
  });

  test("arrow keys move through the options without reaching page navigation", () => {
    const ui = setup("auto");
    const pageKeys = jest.fn();
    document.addEventListener("keydown", pageKeys);
    ui.button.click();
    const down = key(document.activeElement, "ArrowDown");
    expect(document.activeElement.dataset.value).toBe("high");
    expect(down.defaultPrevented).toBe(true);
    key(document.activeElement, "ArrowUp");
    key(document.activeElement, "ArrowUp"); // wraps to the last option
    expect(document.activeElement.dataset.value).toBe("low");
    expect(pageKeys).not.toHaveBeenCalled();
    document.removeEventListener("keydown", pageKeys);
  });

  test("choosing an option updates the select, fires its onchange and closes", () => {
    const ui = setup("auto");
    ui.button.click();
    ui.options().find((o) => o.dataset.value === "low").click();
    expect(ui.select.value).toBe("low");
    expect(window.qualityChanged).toHaveBeenCalledWith("low");
    expect(ui.button.textContent).toBe("Quality: Low");
    expect(ui.menu.hidden).toBe(true);
    expect(document.activeElement).toBe(ui.button);
  });

  test("Escape closes the menu and returns focus; an outside click closes it", () => {
    const ui = setup();
    ui.button.click();
    key(document.activeElement, "Escape");
    expect(ui.menu.hidden).toBe(true);
    expect(document.activeElement).toBe(ui.button);

    ui.button.click();
    document.getElementById("elsewhere").dispatchEvent(new Event("pointerdown", { bubbles: true }));
    expect(ui.menu.hidden).toBe(true);
    expect(window.qualityChanged).not.toHaveBeenCalled();
  });
});
