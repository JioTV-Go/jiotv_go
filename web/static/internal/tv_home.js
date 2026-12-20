// tv_home.js — Android TV style home screen.
//
// The server renders every channel card into #original-channels-grid. This
// script regroups those cards into one horizontal row per category and keeps
// the hero banner in sync with whichever channel is focused or hovered,
// filling it with the programme that is on air right now (from /epg).
//
// It exposes window.tvHome so channels.js (favourites) and index.js (search)
// can put cards back in the right row and refresh row visibility.
(function () {
  const grid = document.getElementById("original-channels-grid");
  const rowsRoot = document.getElementById("tv-rows");
  if (!grid || !rowsRoot) return;

  // Row order, most-watched genres first. Unknown categories follow.
  const ROW_ORDER = ["5", "6", "8", "7", "12", "13", "10", "9", "15", "16", "17", "18", "19"];
  const CARD_SELECTOR = "a.card[data-channel-id]";

  function labelMap(selector) {
    const map = {};
    document.querySelectorAll(selector).forEach((input) => {
      const text = input.closest("label")?.textContent.trim();
      if (text) map[input.value] = text;
    });
    return map;
  }
  const categoryNames = labelMap(".category-checkbox");
  const languageNames = labelMap(".language-checkbox");

  // --- Rows ----------------------------------------------------------------

  const rails = new Map(); // category id -> rail element

  function createRow(categoryId) {
    const name = categoryNames[categoryId] || "More channels";
    const section = document.createElement("section");
    section.className = "tv-row";
    section.dataset.category = categoryId;

    const title = document.createElement("h2");
    title.className = "tv-row-title";
    title.append(document.createTextNode(name));
    const count = document.createElement("span");
    count.className = "tv-row-count";
    title.append(count);

    const rail = document.createElement("div");
    rail.className = "tv-rail";
    rail.setAttribute("role", "list");
    rail.setAttribute("aria-label", name);

    section.append(title, rail);
    rails.set(categoryId, rail);
    return section;
  }

  function buildRows() {
    const groups = new Map();
    grid.querySelectorAll(CARD_SELECTOR).forEach((card) => {
      const category = card.dataset.category || "0";
      if (!groups.has(category)) groups.set(category, []);
      groups.get(category).push(card);
    });

    const ordered = ROW_ORDER.filter((id) => groups.has(id));
    const rest = [...groups.keys()]
      .filter((id) => !ROW_ORDER.includes(id))
      .sort((a, b) => Number(a) - Number(b));

    const fragment = document.createDocumentFragment();
    [...ordered, ...rest].forEach((categoryId) => {
      const section = createRow(categoryId);
      const rail = rails.get(categoryId);
      groups.get(categoryId).forEach((card) => rail.appendChild(card));
      fragment.appendChild(section);
    });
    rowsRoot.appendChild(fragment);
  }

  function railFor(card) {
    return (card && rails.get(card.dataset.category || "0")) || grid;
  }

  function isShown(card) {
    return window.getComputedStyle(card).display !== "none";
  }

  // Hide rows with nothing left to show (after search, favourites or the
  // "hide subscription channels" toggle) and keep the counts honest.
  function refresh() {
    let totalShown = 0;
    let total = 0;
    rowsRoot.querySelectorAll(".tv-row").forEach((section) => {
      const cards = section.querySelectorAll(CARD_SELECTOR);
      let shown = 0;
      cards.forEach((card) => {
        if (isShown(card)) shown++;
      });
      total += cards.length;
      totalShown += shown;
      section.hidden = shown === 0;
      const count = section.querySelector(".tv-row-count");
      if (count) count.textContent = shown ? String(shown) : "";
    });

    const favSection = document.getElementById("favorite-channels-section");
    if (favSection && favSection.style.display !== "none") {
      const favCards = favSection.querySelectorAll(CARD_SELECTOR);
      let favShown = 0;
      favCards.forEach((card) => {
        if (isShown(card)) favShown++;
      });
      total += favCards.length;
      totalShown += favShown;
      favSection.hidden = favShown === 0;
    }

    const noResults = document.getElementById("tv-no-results");
    if (noResults) noResults.hidden = !(total > 0 && totalShown === 0);

    // The fallback grid only matters if some card could not go into a row.
    grid.hidden = !grid.querySelector(CARD_SELECTOR);
  }

  // --- Hero ----------------------------------------------------------------

  const $ = (id) => document.getElementById(id);
  const hero = {
    art: $("tv-hero-art"),
    mark: $("tv-hero-mark"),
    logo: $("tv-hero-logo"),
    kicker: $("tv-hero-kicker"),
    title: $("tv-hero-title"),
    show: $("tv-hero-show"),
    time: $("tv-hero-time"),
    desc: $("tv-hero-desc"),
    progress: $("tv-hero-progress"),
    watch: $("tv-hero-watch"),
    catchup: $("tv-hero-catchup"),
  };
  const hasHero = Boolean(hero.title && hero.show);

  // Matches the fixed bar + hero layout in input.css.
  const tvLayout = window.matchMedia("(min-width: 900px) and (min-height: 540px)");
  const home = document.querySelector(".tv-home");

  const EPG_TTL_MS = 5 * 60 * 1000;
  const epgCache = new Map(); // channel id -> { at, promise }
  let currentCard = null;
  let heroToken = 0;
  let heroTimer = null;

  function formatClock(ms) {
    return new Date(ms).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
  }

  function fetchNowPlaying(channelId) {
    // The EPG API only knows numeric JioTV channel IDs.
    if (!/^\d+$/.test(channelId)) return Promise.resolve(null);

    const cached = epgCache.get(channelId);
    if (cached && Date.now() - cached.at < EPG_TTL_MS) return cached.promise;

    const promise = fetch(`/epg/${encodeURIComponent(channelId)}/0`)
      .then((response) => (response.ok ? response.json() : null))
      .then((data) => {
        const list = data && Array.isArray(data.epg) ? data.epg : [];
        const now = Date.now();
        const current = list.find((show) => show.startEpoch <= now && now < show.endEpoch);
        if (!current) return null;
        return {
          title: current.showname || "",
          description: current.description || current.episode_desc || "",
          start: current.startEpoch,
          end: current.endEpoch,
          poster: current.episodePoster ? "/jtvposter/" + current.episodePoster : "",
        };
      })
      .catch(() => null);

    epgCache.set(channelId, { at: Date.now(), promise });
    return promise;
  }

  function showMark(show) {
    if (!hero.mark) return;
    hero.mark.hidden = !show || !hero.mark.getAttribute("src");
  }

  function renderProgramme(programme, token) {
    if (token !== heroToken) return;

    if (!programme) {
      hero.show.textContent = "Live now";
      hero.time.textContent = "";
      hero.desc.textContent = "";
      if (hero.progress) hero.progress.hidden = true;
      showMark(true);
      return;
    }

    hero.show.textContent = programme.title || "Live now";
    hero.time.textContent =
      programme.start && programme.end ? `${formatClock(programme.start)} – ${formatClock(programme.end)}` : "";
    hero.desc.textContent = programme.description;

    if (hero.progress && programme.start && programme.end > programme.start) {
      const pct = Math.min(100, Math.max(0, ((Date.now() - programme.start) / (programme.end - programme.start)) * 100));
      hero.progress.hidden = false;
      hero.progress.firstElementChild.style.width = pct.toFixed(1) + "%";
    }

    if (programme.poster && hero.art) {
      const img = new Image();
      img.onload = () => {
        if (token !== heroToken) return;
        hero.art.style.backgroundImage = `url("${img.src}")`;
        hero.art.classList.add("is-loaded");
        showMark(false);
      };
      img.onerror = () => {
        if (token === heroToken) showMark(true);
      };
      img.src = programme.poster;
    } else {
      showMark(true);
    }
  }

  function setHero(card) {
    if (!hasHero || !card || card === currentCard) return;
    currentCard = card;
    const token = ++heroToken;

    const name = card.dataset.channelName || card.querySelector(".tv-card-name")?.textContent.trim() || "";
    const kicker = [categoryNames[card.dataset.category], languageNames[card.dataset.language]].filter(Boolean);
    if (card.dataset.hd === "true") kicker.push("HD");

    hero.title.textContent = name;
    hero.kicker.textContent = kicker.join(" · ") || "Live TV";

    const logoURL = card.dataset.logo || card.querySelector("img")?.getAttribute("src") || "";
    if (hero.logo) {
      hero.logo.hidden = !logoURL;
      if (logoURL) hero.logo.src = logoURL;
    }
    if (hero.mark && logoURL) hero.mark.src = logoURL;
    const darkLogo = Boolean(card.querySelector(".tv-tile-dark"));
    hero.logo?.classList.toggle("is-dark", darkLogo);
    hero.mark?.classList.toggle("is-dark", darkLogo);

    if (hero.watch) {
      hero.watch.hidden = false;
      hero.watch.href = card.getAttribute("href") || "#";
    }
    if (hero.catchup) {
      hero.catchup.hidden = card.dataset.catchupAvailable !== "true";
      hero.catchup.href = "/catchup/" + encodeURIComponent(card.dataset.channelId);
    }

    hero.show.textContent = "Checking what's on…";
    hero.time.textContent = "";
    hero.desc.textContent = "";
    if (hero.progress) hero.progress.hidden = true;
    if (hero.art) hero.art.classList.remove("is-loaded");
    showMark(false);

    fetchNowPlaying(card.dataset.channelId).then((programme) => renderProgramme(programme, token));
  }

  function scheduleHero(card, delay) {
    clearTimeout(heroTimer);
    heroTimer = setTimeout(() => setHero(card), delay);
  }

  function firstVisibleCard() {
    return Array.from(document.querySelectorAll(CARD_SELECTOR)).find(isShown) || null;
  }

  if (hasHero) {
    document.addEventListener("focusin", (event) => {
      const card = event.target.closest && event.target.closest(CARD_SELECTOR);
      if (!card) return;
      scheduleHero(card, 160);
      // Remote/keyboard focus: bring the whole row (title included) into
      // view, not just the tile. Mouse clicks are left where they are.
      // In the TV layout the focused row is pinned to the top of the rows
      // area, as on Google TV, so rows never rest half under the hero. On
      // smaller screens the page scrolls normally and the row is only kept in
      // view. Deferred so it runs after remote.js scrolls the tile itself;
      // the row is not an ancestor of the rail, so the rail's sideways scroll
      // continues.
      if (card.matches(":focus-visible")) {
        const row = card.closest(".tv-row");
        const block = tvLayout.matches ? "start" : "nearest";
        if (row) requestAnimationFrame(() => row.scrollIntoView({ block, behavior: "smooth" }));
      }
    });
    // mousemove rather than mouseover: hover is ignored while the remote or
    // keyboard is driving (html.tv-keys, see remote.js), and the mouseover
    // for a tile fires before the first real move clears that flag.
    document.addEventListener(
      "mousemove",
      (event) => {
        if (document.documentElement.classList.contains("tv-keys")) return;
        const card = event.target.closest && event.target.closest(CARD_SELECTOR);
        // Rescheduling on every move also cancels a pending switch when the
        // pointer returns to the tile already shown (setHero ignores it).
        if (card) scheduleHero(card, 260);
      },
      { passive: true }
    );

    // "Watch" acts exactly like selecting the card, so the card's current
    // href (catch-up mode, quality) and the subscription warning still apply.
    hero.watch?.addEventListener("click", (event) => {
      if (!currentCard) return;
      event.preventDefault();
      currentCard.click();
    });
  }

  // tv_logo.js marks white logos as they load; mirror that on the hero.
  document.addEventListener("tv:logo-dark", (event) => {
    if (currentCard && currentCard.contains(event.target)) {
      hero.logo?.classList.add("is-dark");
      hero.mark?.classList.add("is-dark");
    }
  });

  buildRows();

  window.tvHome = { railFor, refresh };

  document.addEventListener("DOMContentLoaded", () => {
    // Let channels.js finish placing favourites first.
    setTimeout(() => {
      refresh();
      setHero(firstVisibleCard());
      // Rows are in place: start at the top and only now turn on row
      // snapping (see .tv-snap in input.css).
      const scroller = document.getElementById("tv-scroll");
      if (scroller) scroller.scrollTop = 0;
      home?.classList.add("tv-snap");
    }, 0);
  });
})();
