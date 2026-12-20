/**
 * @jest-environment jsdom
 */
const { readFileSync } = require("node:fs");

const SOURCE = readFileSync("static/internal/volume.js", "utf8");

function setup(saved) {
  localStorage.clear();
  if (saved) localStorage.setItem("playerVolume", JSON.stringify(saved));
  document.body.innerHTML = '<div class="flowplayer"><video></video></div>';
  delete window.jiotvVolume;
  // Finish the unmute fade-in within a single frame.
  window.requestAnimationFrame = (cb) => {
    cb(performance.now() + 1000);
    return 0;
  };
  window.cancelAnimationFrame = () => {};
  window.eval(SOURCE);
  const video = document.querySelector("video");
  const root = document.querySelector(".flowplayer");
  return {
    video,
    root,
    pill: root.querySelector(".jv-vol"),
    button: root.querySelector(".jv-vol-btn"),
    range: root.querySelector(".jv-vol-range"),
    value: root.querySelector(".jv-vol-value"),
    hud: root.querySelector(".jv-hud"),
    unmute: root.querySelector(".jv-unmute"),
  };
}

const saved = () => JSON.parse(localStorage.getItem("playerVolume"));
const press = (key, init = {}) => {
  const event = new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true, ...init });
  (init.target || document.body).dispatchEvent(event);
  return event;
};

describe("volume.js player volume control", () => {
  test("mounts inside the player and restores the saved level", () => {
    const ui = setup({ level: 0.4, muted: false });
    expect(ui.pill).not.toBeNull();
    expect(ui.hud).not.toBeNull();
    expect(ui.video.volume).toBeCloseTo(0.4);
    expect(ui.range.value).toBe("40");
    expect(ui.value.textContent).toBe("40");
    expect(window.jiotvVolume.ready()).toBe(true);
  });

  // Regression: muting one channel made every channel opened afterwards
  // start muted, because the mute was saved and restored.
  test("a mute from an earlier channel does not carry over", () => {
    const ui = setup({ level: 0.5, muted: true }); // as older versions saved it
    expect(ui.video.muted).toBe(false);
    expect(ui.video.volume).toBeCloseTo(0.5);
    expect(ui.unmute.hidden).toBe(true);
  });

  test("mute button mutes and unmutes back to the remembered level", () => {
    const ui = setup({ level: 0.6, muted: false });
    ui.button.click();
    expect(ui.video.muted).toBe(true);
    expect(saved()).toEqual({ level: 0.6 }); // mute is not saved
    expect(ui.button.getAttribute("aria-label")).toBe("Unmute (M)");
    expect(ui.unmute.hidden).toBe(true); // the user chose silence

    ui.button.click();
    expect(ui.video.muted).toBe(false);
    expect(ui.video.volume).toBeCloseTo(0.6);
    expect(saved()).toEqual({ level: 0.6 });
  });

  test("the slider sets and remembers the level", () => {
    const ui = setup();
    ui.range.value = "25";
    ui.range.dispatchEvent(new Event("input", { bubbles: true }));
    expect(ui.video.volume).toBeCloseTo(0.25);
    expect(ui.value.textContent).toBe("25");
    expect(saved().level).toBeCloseTo(0.25);
  });

  test("M and +/- keys control the volume and claim the key from the player", () => {
    const ui = setup({ level: 0.5, muted: false });
    const up = press("+");
    expect(ui.video.volume).toBeCloseTo(0.55);
    expect(up.defaultPrevented).toBe(true); // Flowplayer skips prevented keys
    expect(ui.hud.classList.contains("is-shown")).toBe(true);

    press("-");
    press("-");
    expect(ui.video.volume).toBeCloseTo(0.45);

    press("m");
    expect(ui.video.muted).toBe(true);
  });

  test("ignores volume keys typed into a text field", () => {
    const ui = setup({ level: 0.5, muted: false });
    const input = document.createElement("input");
    document.body.appendChild(input);
    press("m", { target: input });
    expect(ui.video.muted).toBe(false);
  });

  test("forced muted autoplay offers 'Tap to unmute' without remembering the mute", () => {
    const ui = setup({ level: 0.7, muted: false });
    ui.video.muted = true; // the browser blocked unmuted autoplay
    ui.video.dispatchEvent(new Event("volumechange"));
    expect(ui.unmute.hidden).toBe(false);
    expect(saved().level).toBeCloseTo(0.7);
    expect(saved().muted).not.toBe(true); // the forced mute is not saved

    ui.unmute.click();
    expect(ui.video.muted).toBe(false);
    expect(ui.video.volume).toBeCloseTo(0.7);
    expect(ui.unmute.hidden).toBe(true);
  });

  // Regression: in a background or covered frame the browser pauses
  // animation frames, so the unmute fade-in stalled at volume 0.
  test("the unmute fade-in finishes even if animation frames never run", () => {
    jest.useFakeTimers();
    try {
      const ui = setup({ level: 0.6 });
      window.requestAnimationFrame = () => 1; // frames never delivered
      Object.defineProperty(document, "hidden", { configurable: true, get: () => false });
      ui.button.click(); // mute
      ui.button.click(); // unmute, fading in
      expect(ui.video.volume).toBeLessThan(0.6);
      jest.advanceTimersByTime(500);
      expect(ui.video.muted).toBe(false);
      expect(ui.video.volume).toBeCloseTo(0.6);
    } finally {
      delete document.hidden;
      jest.useRealTimers();
    }
  });

  test("a near-zero saved level (left by the stalled fade) falls back to the default", () => {
    const ui = setup({ level: 0.04 });
    expect(ui.video.volume).toBeCloseTo(0.8);
  });

  test("unmuteIfForced restores sound after a forced mute but respects a chosen mute", () => {
    const ui = setup({ level: 0.6 });
    ui.video.muted = true; // browser forced muted autoplay
    ui.video.dispatchEvent(new Event("volumechange"));
    expect(window.jiotvVolume.unmuteIfForced()).toBe(true);
    expect(ui.video.muted).toBe(false);
    expect(ui.video.volume).toBeCloseTo(0.6);

    ui.button.click(); // the user mutes on purpose
    expect(ui.video.muted).toBe(true);
    expect(window.jiotvVolume.unmuteIfForced()).toBe(false);
    expect(ui.video.muted).toBe(true);
  });

  test("a level change from the player's own shortcut shows the indicator and is remembered", () => {
    const ui = setup({ level: 0.5, muted: false });
    ui.video.volume = 0.65; // e.g. Flowplayer's ArrowUp shortcut
    ui.video.dispatchEvent(new Event("volumechange"));
    expect(ui.hud.classList.contains("is-shown")).toBe(true);
    expect(ui.range.value).toBe("65");
    expect(saved().level).toBeCloseTo(0.65);
  });
});
