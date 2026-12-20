// tv_select.js — themed dropdown for <select data-tv-select="Label">.
//
// A browser's own select menu can't be styled (it opens as a plain square
// list), so each marked select is shown as a pill button with a rounded menu
// in the app's style. The native select stays in the page, hidden, as the
// source of truth: choosing an option sets its value and fires "change", so
// existing handlers (onchange="...") keep working.
//
// Options may carry data-name (short name for the button) and data-hint (a
// second line in the menu); the select may carry data-order="a,b,c".
// Keyboard/remote: arrows move, Enter/Space choose, Escape/Back close.
(function () {
  if (window.__tvSelectRegistered) return;
  window.__tvSelectRegistered = true;

  const SVG_NS = "http://www.w3.org/2000/svg";
  const CLOSE_KEYS = ["Escape", "Back", "GoBack", "BrowserBack"];
  let openMenu = null; // the currently open control, if any

  function svg(pathD, className) {
    const icon = document.createElementNS(SVG_NS, "svg");
    icon.setAttribute("viewBox", "0 0 24 24");
    icon.setAttribute("fill", "none");
    icon.setAttribute("stroke", "currentColor");
    icon.setAttribute("stroke-width", "2.2");
    icon.setAttribute("aria-hidden", "true");
    if (className) icon.setAttribute("class", className);
    const path = document.createElementNS(SVG_NS, "path");
    path.setAttribute("stroke-linecap", "round");
    path.setAttribute("stroke-linejoin", "round");
    path.setAttribute("d", pathD);
    icon.appendChild(path);
    return icon;
  }

  function orderedOptions(select) {
    const options = Array.from(select.options);
    const order = (select.dataset.order || "").split(",").map((v) => v.trim()).filter(Boolean);
    if (!order.length) return options;
    const rank = (option) => {
      const index = order.indexOf(option.value);
      return index === -1 ? order.length : index;
    };
    return options.slice().sort((a, b) => rank(a) - rank(b));
  }

  function enhance(select) {
    if (select.dataset.tvSelectReady) return;
    select.dataset.tvSelectReady = "1";
    const label = select.dataset.tvSelect || "";
    const menuId = (select.id || "tv-select") + "-menu";

    const wrap = document.createElement("div");
    wrap.className = "tv-select";

    const button = document.createElement("button");
    button.type = "button";
    button.className = "tv-pill tv-select-button";
    button.setAttribute("aria-haspopup", "listbox");
    button.setAttribute("aria-expanded", "false");
    button.setAttribute("aria-controls", menuId);
    const buttonText = document.createElement("span");
    button.append(buttonText, svg("m19.5 8.25-7.5 7.5-7.5-7.5", "tv-select-chevron"));

    const menu = document.createElement("div");
    menu.className = "tv-select-menu";
    menu.id = menuId;
    menu.setAttribute("role", "listbox");
    if (label) menu.setAttribute("aria-label", label);
    menu.hidden = true;

    const items = orderedOptions(select).map((option) => {
      const item = document.createElement("button");
      item.type = "button";
      item.className = "tv-select-option";
      item.setAttribute("role", "option");
      item.dataset.value = option.value;
      const text = document.createElement("span");
      text.className = "tv-select-option-text";
      const name = document.createElement("span");
      name.className = "tv-select-option-name";
      name.textContent = option.dataset.name || option.text;
      text.append(name);
      if (option.dataset.hint) {
        const hint = document.createElement("span");
        hint.className = "tv-select-option-hint";
        hint.textContent = option.dataset.hint;
        text.append(hint);
      }
      item.append(text, svg("m4.5 12.75 6 6 9-13.5", "tv-select-check"));
      item.addEventListener("click", () => choose(option.value));
      menu.append(item);
      return item;
    });

    select.before(wrap);
    wrap.append(button, menu, select);
    select.hidden = true;
    select.tabIndex = -1;

    function sync() {
      const current = select.options[select.selectedIndex];
      const name = current ? current.dataset.name || current.text : "";
      buttonText.textContent = label ? `${label}: ${name}` : name;
      button.setAttribute("aria-label", label ? `${label}: ${name}. Change ${label.toLowerCase()}` : name);
      items.forEach((item) => item.setAttribute("aria-selected", String(item.dataset.value === select.value)));
    }

    function open() {
      if (openMenu && openMenu !== control) openMenu.close(false);
      menu.hidden = false;
      button.setAttribute("aria-expanded", "true");
      wrap.classList.add("is-open");
      openMenu = control;
      const selected = items.find((item) => item.dataset.value === select.value) || items[0];
      if (selected) selected.focus({ preventScroll: true });
    }

    function close(returnFocus = true) {
      if (menu.hidden) return;
      menu.hidden = true;
      button.setAttribute("aria-expanded", "false");
      wrap.classList.remove("is-open");
      if (openMenu === control) openMenu = null;
      if (returnFocus) button.focus({ preventScroll: true });
    }

    function choose(value) {
      const changed = select.value !== value;
      select.value = value;
      sync();
      close();
      if (changed) select.dispatchEvent(new Event("change", { bubbles: true }));
    }

    button.addEventListener("click", () => (menu.hidden ? open() : close()));

    // Own the keys while the menu is open, so remote.js doesn't move focus
    // out of the menu spatially.
    menu.addEventListener("keydown", (event) => {
      const index = items.indexOf(document.activeElement);
      let next = null;
      if (event.key === "ArrowDown") next = items[(index + 1) % items.length];
      else if (event.key === "ArrowUp") next = items[(index - 1 + items.length) % items.length];
      else if (event.key === "Home") next = items[0];
      else if (event.key === "End") next = items[items.length - 1];
      else if (CLOSE_KEYS.includes(event.key)) close();
      else if (event.key === "Tab") close(false);
      else return;
      if (event.key !== "Tab") {
        event.preventDefault();
        event.stopPropagation();
      }
      if (next) next.focus({ preventScroll: true });
    });

    select.addEventListener("change", sync);

    const control = { close, sync, wrap };
    sync();
    return control;
  }

  // Close on a click anywhere else.
  document.addEventListener("pointerdown", (event) => {
    if (openMenu && !openMenu.wrap.contains(event.target)) openMenu.close(false);
  });

  function enhanceAll() {
    document.querySelectorAll("select[data-tv-select]").forEach(enhance);
  }

  enhanceAll();
  document.addEventListener("DOMContentLoaded", enhanceAll);
  window.tvSelect = { enhanceAll };
})();
