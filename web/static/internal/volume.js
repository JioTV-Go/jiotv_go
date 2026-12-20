// volume.js — modern volume control shared by the HLS (Flowplayer) and DRM
// (Shaka) player pages. It drives the page's <video> element directly, so it
// works the same with either player library:
//
// - a glass pill with a level-aware speaker icon, a filled slider and the
//   percentage; it fades in with activity and hides when idle;
// - an Android TV style level indicator on the right edge whenever the volume
//   changes from the keyboard, remote, wheel or the player's own shortcuts;
// - a "Tap to unmute" pill when the browser forced muted autoplay;
// - a short fade-in when unmuting, and the volume level remembered across
//   channels (localStorage). Mute is not carried over: every channel starts
//   with sound unless the browser forces muted autoplay;
// - keys: M mute, + / - volume, and the media volume keys. The watch page
//   forwards these too (remote.js), through window.jiotvVolume.
(function () {
  if (window.jiotvVolume) return;

  const STORAGE_KEY = "playerVolume";
  const STEP = 0.05;
  const DEFAULT_LEVEL = 0.8;
  const IDLE_MS = 2800;
  const HUD_MS = 1300;
  const RAMP_MS = 220;
  const SVG_NS = "http://www.w3.org/2000/svg";

  // Material-style speaker glyphs (24x24), chosen by level.
  const ICONS = {
    muted:
      "M16.5 12c0-1.77-1.02-3.29-2.5-4.03v2.21l2.45 2.45c.03-.2.05-.41.05-.63zm2.5 0c0 .94-.2 1.82-.54 2.64l1.51 1.51C20.63 14.91 21 13.5 21 12c0-4.28-2.99-7.86-7-8.77v2.06c2.89.86 5 3.54 5 6.71zM4.27 3 3 4.27 7.73 9H3v6h4l5 5v-6.73l4.25 4.25c-.67.52-1.42.93-2.25 1.18v2.06c1.38-.31 2.63-.95 3.69-1.81L19.73 21 21 19.73l-9-9L4.27 3zM12 4 9.91 6.09 12 8.18V4z",
    low: "M7 9v6h4l5 5V4l-5 5H7z",
    mid: "M18.5 12c0-1.77-1.02-3.29-2.5-4.03v8.05c1.48-.73 2.5-2.25 2.5-4.02zM5 9v6h4l5 5V4L9 9H5z",
    high:
      "M3 9v6h4l5 5V4L7 9H3zm13.5 3c0-1.77-1.02-3.29-2.5-4.03v8.05c1.48-.73 2.5-2.25 2.5-4.02zM14 3.23v2.06c2.89.86 5 3.54 5 6.71s-2.11 5.85-5 6.71v2.06c4.01-.91 7-4.49 7-8.77s-2.99-7.86-7-8.77z",
  };

  const clamp = (n) => Math.min(1, Math.max(0, Math.round(n * 100) / 100));

  // Only the level is remembered. A mute chosen on one channel stays on that
  // page; the next channel starts with sound (older saves that also stored
  // "muted" are read for the level only).
  function loadState() {
    try {
      const saved = JSON.parse(localStorage.getItem(STORAGE_KEY));
      // Below 5% is treated as unset: such levels came from a stalled fade
      // in an earlier version and would make every channel sound silent.
      if (saved && typeof saved.level === "number" && saved.level >= 0.05) {
        return { level: clamp(saved.level), muted: false };
      }
    } catch (_) {
      // corrupt or unavailable storage: fall back to defaults
    }
    return { level: DEFAULT_LEVEL, muted: false };
  }

  function saveState(state) {
    try {
      localStorage.setItem(STORAGE_KEY, JSON.stringify({ level: state.level }));
    } catch (_) {
      // private mode / quota: keep working without persistence
    }
  }

  function icon(name) {
    const svg = document.createElementNS(SVG_NS, "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("aria-hidden", "true");
    const path = document.createElementNS(SVG_NS, "path");
    path.setAttribute("d", ICONS[name]);
    svg.appendChild(path);
    return svg;
  }

  function setIcon(host, name) {
    if (host.dataset.icon === name) return;
    host.dataset.icon = name;
    host.replaceChildren(icon(name));
  }

  function iconFor(level, muted) {
    if (muted || level === 0) return "muted";
    if (level < 0.34) return "low";
    if (level < 0.67) return "mid";
    return "high";
  }

  function el(tag, className, attrs = {}) {
    const node = document.createElement(tag);
    if (className) node.className = className;
    Object.entries(attrs).forEach(([key, value]) => node.setAttribute(key, value));
    return node;
  }

  function isEditable(target) {
    if (!target) return false;
    if (target.isContentEditable) return true;
    if (target.tagName === "TEXTAREA" || target.tagName === "SELECT") return true;
    return target.tagName === "INPUT" && !["range", "checkbox", "radio", "button"].includes(target.type);
  }

  function attach(video) {
    const state = loadState();
    // What this script last wrote, to tell our own changes from the player's
    // (keyboard shortcuts) or the browser's (forced muted autoplay).
    let ours = { volume: null, muted: null };
    let rampFrame = 0;
    let rampSafety = 0;
    let idleTimer = 0;
    let hudTimer = 0;

    const root =
      video.closest(".flowplayer, .shaka-video-container, [data-shaka-player-container]") ||
      video.parentElement ||
      document.body;
    if (getComputedStyle(root).position === "static") root.style.position = "relative";

    // --- DOM ---------------------------------------------------------------
    const pill = el("div", "jv-vol", { role: "group", "aria-label": "Volume" });
    const button = el("button", "jv-vol-btn", { type: "button" });
    const range = el("input", "jv-vol-range", {
      type: "range",
      min: "0",
      max: "100",
      step: "1",
      "aria-label": "Volume",
    });
    const value = el("output", "jv-vol-value", { "aria-hidden": "true" });
    pill.append(button, range, value);

    const hud = el("div", "jv-hud", { "aria-hidden": "true" });
    const hudFill = el("div", "jv-hud-fill");
    const hudValue = el("span", "jv-hud-value");
    const hudIcon = el("span", "jv-hud-icon");
    hud.append(hudFill, hudValue, hudIcon);

    const unmute = el("button", "jv-unmute", { type: "button" });
    unmute.hidden = true;
    unmute.append(icon("muted"), document.createTextNode("Tap to unmute"));

    // Live region so screen readers hear volume changes made with keys.
    const live = el("span", "", { "aria-live": "polite", style: "position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0)" });

    root.append(pill, hud, unmute, live);

    // --- Rendering -----------------------------------------------------------
    function render() {
      const muted = video.muted || video.volume === 0;
      const level = muted ? 0 : clamp(video.volume);
      const pct = Math.round(level * 100);
      const name = iconFor(level, muted);

      setIcon(button, name);
      button.setAttribute("aria-label", muted ? "Unmute (M)" : "Mute (M)");
      button.title = muted ? "Unmute (M)" : "Mute (M)";
      range.value = String(pct);
      range.style.setProperty("--jv-level", String(pct));
      range.setAttribute("aria-valuetext", muted ? "Muted" : `${pct}%`);
      value.textContent = String(pct);

      hudFill.style.height = `${pct}%`;
      hudValue.textContent = muted ? "" : String(pct);
      hud.classList.toggle("is-muted", muted);
      setIcon(hudIcon, name);

      // Offer "Tap to unmute" only when the mute was forced on us (autoplay
      // policy), not when the user chose silence.
      unmute.hidden = !(video.muted && !state.muted);
    }

    function showHud() {
      hud.classList.add("is-shown");
      clearTimeout(hudTimer);
      hudTimer = setTimeout(() => hud.classList.remove("is-shown"), HUD_MS);
      const muted = video.muted || video.volume === 0;
      live.textContent = muted ? "Muted" : `Volume ${Math.round(video.volume * 100)}%`;
    }

    function wake() {
      pill.classList.add("is-active");
      clearTimeout(idleTimer);
      idleTimer = setTimeout(() => pill.classList.remove("is-active"), IDLE_MS);
    }

    // --- Writing the volume ----------------------------------------------------
    function write(volume, muted) {
      ours = { volume, muted };
      video.muted = muted;
      video.volume = volume;
    }

    function cancelRamp() {
      if (rampFrame) cancelAnimationFrame(rampFrame);
      rampFrame = 0;
      clearTimeout(rampSafety);
      rampSafety = 0;
    }

    // Glide to the target instead of jumping, so unmuting never blasts.
    function rampTo(target) {
      cancelRamp();
      const start = video.muted ? 0 : video.volume;
      const reduce = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
      if (
        reduce ||
        document.hidden ||
        typeof requestAnimationFrame !== "function" ||
        Math.abs(target - start) < 0.01
      ) {
        write(target, false);
        render();
        return;
      }
      write(start, false);
      const t0 = performance.now();
      const frame = (now) => {
        const t = Math.min(1, (now - t0) / RAMP_MS);
        const eased = 1 - Math.pow(1 - t, 3);
        write(start + (target - start) * eased, false);
        render();
        rampFrame = t < 1 ? requestAnimationFrame(frame) : 0;
      };
      rampFrame = requestAnimationFrame(frame);
      // Browsers pause animation frames in background or covered tabs and
      // frames; never leave the volume stuck low (or at 0) mid-fade.
      rampSafety = setTimeout(() => {
        if (!rampFrame) return;
        cancelRamp();
        write(target, false);
        render();
      }, RAMP_MS + 150);
    }

    function setLevel(level, { hud = false, ramp = false } = {}) {
      const target = clamp(level);
      state.level = target > 0 ? target : state.level;
      state.muted = target === 0;
      saveState(state);
      if (target === 0) {
        cancelRamp();
        write(0, true);
        render();
      } else if (ramp) {
        rampTo(target);
      } else {
        cancelRamp();
        write(target, false);
        render();
      }
      if (hud) showHud();
      wake();
    }

    function step(delta, opts = { hud: true }) {
      const current = video.muted ? 0 : video.volume;
      setLevel(current + delta, { hud: opts.hud });
    }

    function toggleMute(opts = { hud: true }) {
      if (video.muted || video.volume === 0) {
        setLevel(state.level || DEFAULT_LEVEL, { hud: opts.hud, ramp: true });
        if (video.paused && typeof video.play === "function") {
          const playing = video.play();
          if (playing && typeof playing.catch === "function") playing.catch(() => {});
        }
      } else {
        cancelRamp();
        state.muted = true;
        saveState(state);
        write(video.volume, true);
        render();
        if (opts.hud) showHud();
        wake();
      }
    }

    // --- Inputs -----------------------------------------------------------------
    button.addEventListener("click", () => toggleMute({ hud: false }));
    unmute.addEventListener("click", () => toggleMute({ hud: true }));

    range.addEventListener("input", () => setLevel(Number(range.value) / 100));

    // Arrow keys on the slider: our own 5% steps. Stop the browser's 1% step
    // and the player's own arrow shortcut (Flowplayer skips prevented events)
    // so a single press moves the level once.
    range.addEventListener("keydown", (event) => {
      const up = event.key === "ArrowUp" || event.key === "ArrowRight";
      const down = event.key === "ArrowDown" || event.key === "ArrowLeft";
      if (!up && !down) return;
      event.preventDefault();
      event.stopPropagation();
      step(up ? STEP : -STEP, { hud: false });
    });

    pill.addEventListener(
      "wheel",
      (event) => {
        event.preventDefault();
        step(event.deltaY < 0 ? STEP : -STEP, { hud: false });
      },
      { passive: false }
    );

    document.addEventListener("keydown", (event) => {
      if (event.ctrlKey || event.altKey || event.metaKey || isEditable(event.target)) return;
      const key = event.key;
      let handled = true;
      if (key === "m" || key === "M" || key === "AudioVolumeMute") toggleMute();
      else if (key === "+" || key === "=" || key === "AudioVolumeUp") step(STEP);
      else if (key === "-" || key === "_" || key === "AudioVolumeDown") step(-STEP);
      else handled = false;
      if (handled) event.preventDefault();
    });

    ["pointermove", "pointerdown", "touchstart", "keydown"].forEach((type) =>
      root.addEventListener(type, wake, { passive: true })
    );

    // Browsers only allow sound after a real user action, so a channel may
    // start muted. Turn the sound on at the first click, tap or key press
    // anywhere in the player, unless the user muted on purpose. The volume
    // pill and "Tap to unmute" handle their own clicks.
    function unmuteIfForced() {
      if (!video.muted || state.muted) return false;
      toggleMute({ hud: true });
      return true;
    }
    const VOLUME_KEYS = new Set(["m", "M", "AudioVolumeMute", "+", "=", "AudioVolumeUp", "-", "_", "AudioVolumeDown"]);
    ["pointerdown", "keydown"].forEach((type) =>
      document.addEventListener(
        type,
        (event) => {
          // Only real input can grant sound; synthetic events would make the
          // browser pause the video instead.
          if (!event.isTrusted) return;
          if (event.type === "keydown" && VOLUME_KEYS.has(event.key)) return; // handled as volume keys
          if (event.target.closest && event.target.closest(".jv-vol, .jv-unmute")) return;
          unmuteIfForced();
        },
        true
      )
    );

    // Changes we did not make: the player's own shortcuts (e.g. Flowplayer's
    // arrow keys) or the browser muting autoplay. Show and remember level
    // changes; never persist a forced mute.
    video.addEventListener("volumechange", () => {
      const external =
        ours.muted !== video.muted || ours.volume === null || Math.abs(ours.volume - video.volume) > 0.001;
      const levelChanged = ours.volume !== null && Math.abs(ours.volume - video.volume) > 0.001;
      ours = { volume: video.volume, muted: video.muted };
      if (external && levelChanged && !video.muted) {
        state.level = clamp(video.volume) || state.level;
        state.muted = false;
        saveState(state);
        showHud();
        wake();
      }
      render();
    });

    // --- Start --------------------------------------------------------------------
    // Restore the saved level. Mute is left to the player's autoplay attempt:
    // it starts with sound, or muted if the browser insists, which shows
    // "Tap to unmute".
    ours = { volume: state.level, muted: video.muted };
    video.volume = state.level;
    render();
    wake();

    return {
      get: () => ({ level: video.muted ? 0 : clamp(video.volume), muted: video.muted }),
      set: (level) => setLevel(level, { hud: true }),
      step: (delta) => step(delta),
      toggleMute: () => toggleMute(),
      unmuteIfForced: () => unmuteIfForced(),
      elements: { pill, button, range, hud, unmute },
    };
  }

  // Flowplayer creates its <video> after this script runs; wait for it.
  function whenVideo(callback) {
    const existing = document.querySelector("video");
    if (existing) return callback(existing);
    const observer = new MutationObserver(() => {
      const video = document.querySelector("video");
      if (video) {
        observer.disconnect();
        callback(video);
      }
    });
    observer.observe(document.documentElement, { childList: true, subtree: true });
  }

  // Public API (used by the watch page to forward keys, and by tests). Calls
  // made before the video exists are ignored.
  let control = null;
  window.jiotvVolume = {
    ready: () => Boolean(control),
    get: () => control && control.get(),
    set: (level) => control && control.set(level),
    step: (delta) => control && control.step(delta),
    toggleMute: () => control && control.toggleMute(),
    unmuteIfForced: () => Boolean(control && control.unmuteIfForced()),
    _attach: (video) => (control = attach(video)),
  };

  whenVideo((video) => {
    control = attach(video);
  });
})();
