// clock.js — wall clock in the top bar, like the Android TV home screen.
(function () {
  const clock = document.getElementById("tv-clock");
  if (!clock) return;

  function render() {
    const now = new Date();
    clock.textContent = now.toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
    clock.setAttribute("datetime", now.toISOString());
  }

  render();
  // Re-sync on the next minute boundary, then tick once a minute.
  setTimeout(() => {
    render();
    setInterval(render, 60 * 1000);
  }, 60 * 1000 - (Date.now() % (60 * 1000)));
})();
