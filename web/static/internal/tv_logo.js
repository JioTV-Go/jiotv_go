// tv_logo.js — pick a light or dark tile for each channel logo.
//
// Most channel logos are dark artwork on transparent PNGs and need a light
// tile, but some (e.g. the Colors family) are white and vanish on it. Each
// img.tv-logo is sampled once it loads; mostly-white ones get .tv-tile-dark on
// their tile and fire a bubbling "tv:logo-dark" event for anything mirroring
// the logo elsewhere (the home hero).
(function () {
  if (window.__tvLogoToneRegistered) return;
  window.__tvLogoToneRegistered = true;

  const SIZE = 24;
  const canvas = document.createElement("canvas");
  canvas.width = canvas.height = SIZE;
  const ctx = canvas.getContext && canvas.getContext("2d", { willReadFrequently: true });

  function isLightLogo(img) {
    if (!ctx || !img.naturalWidth) return false;
    try {
      ctx.clearRect(0, 0, SIZE, SIZE);
      ctx.drawImage(img, 0, 0, SIZE, SIZE);
      const { data } = ctx.getImageData(0, 0, SIZE, SIZE);
      let sum = 0;
      let opaque = 0;
      let nearWhite = 0;
      for (let i = 0; i < data.length; i += 4) {
        if (data[i + 3] < 120) continue;
        const luminance = (0.2126 * data[i] + 0.7152 * data[i + 1] + 0.0722 * data[i + 2]) / 255;
        sum += luminance;
        opaque++;
        if (luminance > 0.85) nearWhite++;
      }
      // A logo that fills its box carries its own background: leave it.
      if (opaque <= 12 || opaque >= SIZE * SIZE * 0.9) return false;
      // Mostly light artwork, or a large share of white lettering (measured:
      // the Colors logos are 39-59% near-white, dark-on-white logos under 30%).
      return sum / opaque > 0.8 || nearWhite / opaque >= 0.35;
    } catch (_) {
      return false; // cross-origin custom-channel logo: canvas is tainted
    }
  }

  function classify(img) {
    if (!img || img.dataset.toneChecked) return;
    img.dataset.toneChecked = "1";
    if (!isLightLogo(img)) return;
    img.closest(".tv-tile")?.classList.add("tv-tile-dark");
    img.dispatchEvent(new CustomEvent("tv:logo-dark", { bubbles: true }));
  }

  // Image load events do not bubble, so listen in the capture phase.
  document.addEventListener(
    "load",
    (event) => {
      const img = event.target;
      if (img instanceof HTMLImageElement && img.classList.contains("tv-logo")) classify(img);
    },
    true
  );

  function scan(root) {
    (root || document).querySelectorAll("img.tv-logo").forEach((img) => {
      if (img.complete) classify(img);
    });
  }

  window.tvLogoTone = { classify, scan };
  scan();
})();
