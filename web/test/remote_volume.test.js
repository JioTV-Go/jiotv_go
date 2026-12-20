/**
 * @jest-environment jsdom
 */
const { readFileSync } = require("node:fs");

// The watch page hosts the player in an iframe; remote.js forwards the
// volume keys to the player's control (volume.js) so they work without
// clicking into the video first.
describe("remote.js forwards volume keys to the player iframe", () => {
  let volume;

  beforeAll(() => {
    document.body.innerHTML = '<input id="search" type="search"><iframe id="playerIframe"></iframe>';
    volume = { ready: () => true, toggleMute: jest.fn(), step: jest.fn() };
    document.getElementById("playerIframe").contentWindow.jiotvVolume = volume;
    window.eval(readFileSync("static/internal/remote.js", "utf8"));
  });

  beforeEach(() => {
    volume.toggleMute.mockClear();
    volume.step.mockClear();
    document.activeElement.blur();
  });

  const press = (key, init = {}) => {
    const event = new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true, ...init });
    (init.target || document.body).dispatchEvent(event);
    return event;
  };

  test("M toggles mute", () => {
    const event = press("m");
    expect(volume.toggleMute).toHaveBeenCalledTimes(1);
    expect(event.defaultPrevented).toBe(true);
  });

  test("+ (typed with Shift) and - step the volume", () => {
    press("+", { shiftKey: true });
    press("-");
    expect(volume.step).toHaveBeenNthCalledWith(1, 0.05);
    expect(volume.step).toHaveBeenNthCalledWith(2, -0.05);
  });

  test("keys typed into a text field are left alone", () => {
    const search = document.getElementById("search");
    search.focus();
    press("m", { target: search });
    expect(volume.toggleMute).not.toHaveBeenCalled();
  });
});
