/**
 * Utility functions to reduce code repetition across the application
 */

// DOM Utilities
/**
 * Safely get DOM element by ID with optional error handling
 * @param {string} id - Element ID
 * @param {boolean} suppressError - Whether to suppress console errors
 * @returns {Element|null} - DOM element or null if not found
 */
function safeGetElementById(id, suppressError = false) {
  const element = document.getElementById(id);
  if (!element && !suppressError) {
    console.warn(`Element with ID '${id}' not found`);
  }
  return element;
}

/**
 * Get multiple DOM elements by their IDs
 * @param {string[]} ids - Array of element IDs
 * @param {boolean} suppressError - Whether to suppress console errors
 * @returns {Object} - Object with ID as key and element as value
 */
function safeGetElementsById(ids, suppressError = false) {
  const elements = {};
  ids.forEach(id => {
    elements[id] = safeGetElementById(id, suppressError);
  });
  return elements;
}

/**
 * Create DOM element with attributes and content
 * @param {string} tagName - Element tag name
 * @param {Object} attributes - Object with attribute key-value pairs
 * @param {string} content - Inner text content
 * @param {string} innerHTML - Inner HTML content (takes precedence over content)
 * @returns {Element} - Created DOM element
 */
function createElement(tagName, attributes = {}, content = '', innerHTML = '') {
  const element = document.createElement(tagName);
  
  // Set attributes
  Object.entries(attributes).forEach(([key, value]) => {
    if (key === 'className') {
      element.className = value;
    } else {
      element.setAttribute(key, value);
    }
  });
  
  // Set content
  if (innerHTML) {
    element.innerHTML = innerHTML;
  } else if (content) {
    element.textContent = content;
  }
  
  return element;
}

// CSS Class Utilities
/**
 * Toggle CSS classes on element with conditional logic
 * @param {Element} element - DOM element
 * @param {string} addClass - Class to add
 * @param {string} removeClass - Class to remove
 * @param {boolean} condition - Condition to determine action
 */
function toggleClasses(element, addClass, removeClass, condition) {
  if (!element) return;
  
  if (condition) {
    if (removeClass) element.classList.remove(removeClass);
    if (addClass) element.classList.add(addClass);
  } else {
    if (addClass) element.classList.remove(addClass);
    if (removeClass) element.classList.add(removeClass);
  }
}

/**
 * Set element visibility by toggling hidden class
 * @param {Element} element - DOM element
 * @param {boolean} visible - Whether element should be visible
 */
function setElementVisibility(element, visible) {
  if (!element) return;
  toggleClasses(element, null, 'hidden', visible);
}

// LocalStorage Utilities
/**
 * Safely get item from localStorage with JSON parsing
 * @param {string} key - Storage key
 * @param {*} defaultValue - Default value if key doesn't exist or parsing fails
 * @returns {*} - Parsed value or default
 */
function getLocalStorageItem(key, defaultValue = null) {
  try {
    const item = localStorage.getItem(key);
    if (item === null) return defaultValue;
    return JSON.parse(item);
  } catch (error) {
    console.error(`Error parsing localStorage item '${key}':`, error);
    return defaultValue;
  }
}

/**
 * Safely set item in localStorage with JSON stringification
 * @param {string} key - Storage key
 * @param {*} value - Value to store
 * @returns {boolean} - Whether operation succeeded
 */
function setLocalStorageItem(key, value) {
  try {
    localStorage.setItem(key, JSON.stringify(value));
    return true;
  } catch (error) {
    console.error(`Error setting localStorage item '${key}':`, error);
    return false;
  }
}

/**
 * Remove item from localStorage
 * @param {string} key - Storage key
 * @returns {boolean} - Whether operation succeeded
 */
function removeLocalStorageItem(key) {
  try {
    localStorage.removeItem(key);
    return true;
  } catch (error) {
    console.error(`Error removing localStorage item '${key}':`, error);
    return false;
  }
}

const SUBSCRIPTION_WARNING_STORAGE_KEY = "subscriptionWarningSuppressed";

function getSubscriptionWarningSuppressions() {
  const suppressed = getLocalStorageItem(SUBSCRIPTION_WARNING_STORAGE_KEY, []);
  return Array.isArray(suppressed) ? suppressed.filter(id => typeof id === "string") : [];
}

function isSubscriptionWarningSuppressed(channelId) {
  return getSubscriptionWarningSuppressions().includes(String(channelId));
}

function suppressSubscriptionWarning(channelId) {
  const id = String(channelId);
  const suppressed = getSubscriptionWarningSuppressions();
  if (!suppressed.includes(id)) {
    setLocalStorageItem(SUBSCRIPTION_WARNING_STORAGE_KEY, [...suppressed, id]);
  }
}

function initSubscriptionWarnings() {
  const modal = safeGetElementById("locked_channel_modal", true);
  if (!modal) return;

  const message = safeGetElementById("locked-channel-message", true);
  const suppressCheckbox = safeGetElementById("locked-channel-suppress", true);
  const cancelButton = safeGetElementById("locked-channel-cancel", true);
  const continueButton = safeGetElementById("locked-channel-continue", true);
  const backdrop = safeGetElementById("locked-channel-backdrop", true);
  let pendingHref = null;
  let pendingChannelId = null;

  const close = () => {
    modal.classList.remove("modal-open");
    pendingHref = null;
    pendingChannelId = null;
  };

  document.addEventListener("click", (event) => {
    if (event.target.closest(".favorite-btn")) return;
    const card = event.target.closest('a.card[data-requires-subscription="true"]');
    const channelId = card?.dataset.channelId;
    if (!card || !channelId || isSubscriptionWarningSuppressed(channelId) || modal.classList.contains("modal-open")) return;

    event.preventDefault();
    pendingHref = card.href;
    pendingChannelId = channelId;
    const name = card.dataset.channelName || card.querySelector(".font-bold, .font-semibold")?.textContent?.trim() || "This channel";
    const provider = card.dataset.subscriptionProvider;
    const providerLabels = {
      zee5: "Zee5 subscription",
      jiohotstar: "JioHotstar subscription",
      jiotv: "JioTV subscription",
    };
    const providerLabel = providerLabels[provider] || "separate subscription";
    if (message) message.textContent = `${name} may require a ${providerLabel}. Playback may fail unless your account is entitled.`;
    if (suppressCheckbox) suppressCheckbox.checked = false;
    modal.classList.add("modal-open");
  });

  cancelButton?.addEventListener("click", close);
  backdrop?.addEventListener("click", close);
  continueButton?.addEventListener("click", () => {
    const href = pendingHref;
    if (suppressCheckbox?.checked && pendingChannelId) suppressSubscriptionWarning(pendingChannelId);
    close();
    if (href) window.location.href = href;
  });
}


// URL Utilities
/**
 * Get current URL search parameters
 * @returns {URLSearchParams} - URL search parameters object
 */
function getCurrentUrlParams() {
  return new URLSearchParams(window.location.search);
}

/**
 * Update URL search parameter without page reload
 * @param {string} key - Parameter key
 * @param {string} value - Parameter value (empty string to remove)
 * @param {Function} replaceStateFunc - Optional custom history.replaceState function
 */
function updateUrlParameter(key, value, replaceStateFunc = null) {
  const url = new URL(window.location.href);
  
  if (value && value.trim() !== '') {
    url.searchParams.set(key, value);
  } else {
    url.searchParams.delete(key);
  }
  
  const newUrl = `${url.pathname}?${url.searchParams}`;
  
  if (replaceStateFunc) {
    replaceStateFunc({}, '', newUrl);
  } else {
    window.history.replaceState({}, '', newUrl);
  }
}

/**
 * Update multiple URL search parameters
 * @param {Object} params - Object with key-value pairs to update
 * @param {Function} replaceStateFunc - Optional custom history.replaceState function
 */
function updateUrlParameters(params, replaceStateFunc = null) {
  const url = new URL(window.location.href);
  
  Object.entries(params).forEach(([key, value]) => {
    if (value && value.trim() !== '') {
      url.searchParams.set(key, value);
    } else {
      url.searchParams.delete(key);
    }
  });
  
  const newUrl = `${url.pathname}?${url.searchParams}`;
  
  if (replaceStateFunc) {
    replaceStateFunc({}, '', newUrl);
  } else {
    window.history.replaceState({}, '', newUrl);
  }
}

// Fetch Utilities
/**
 * Make POST request with JSON body and common error handling
 * @param {string} url - Request URL
 * @param {Object} data - Data to send in request body
 * @param {Object} options - Additional fetch options
 * @returns {Promise} - Fetch response promise
 */
async function postJSON(url, data, options = {}) {
  const defaultOptions = {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
    },
    body: JSON.stringify(data),
  };
  
  const fetchOptions = { ...defaultOptions, ...options };
  
  try {
    const response = await fetch(url, fetchOptions);
    return await response.json();
  } catch (error) {
    console.error(`Error making POST request to ${url}:`, error);
    throw error;
  }
}

/**
 * Make GET request with common error handling
 * @param {string} url - Request URL
 * @param {Object} options - Additional fetch options
 * @returns {Promise} - Fetch response promise
 */
async function getJSON(url, options = {}) {
  try {
    const response = await fetch(url, options);
    if (!response.ok) {
      throw new Error(`HTTP error! status: ${response.status}`);
    }
    return await response.json();
  } catch (error) {
    console.error(`Error making GET request to ${url}:`, error);
    throw error;
  }
}

// Icon and Button Utilities
/**
 * Update favorite button state with star/x icons
 * @param {string} channelId - Channel ID
 * @param {boolean} isFavorite - Whether channel is favorited
 */
function updateFavoriteButtonState(channelId, isFavorite) {
  const elements = safeGetElementsById([
    `favorite-btn-${channelId}`,
    `star-icon-${channelId}`,
    `x-icon-${channelId}`
  ], true);
  
  const { [`favorite-btn-${channelId}`]: button, [`star-icon-${channelId}`]: starIcon, [`x-icon-${channelId}`]: xIcon } = elements;
  
  if (button) {
    toggleClasses(button, 'favorited', null, isFavorite);
  }
  
  if (starIcon && xIcon) {
    setElementVisibility(starIcon, !isFavorite);
    setElementVisibility(xIcon, isFavorite);
  }
}

let logoTileProbeCanvas = null;

/**
 * Inspect same-origin transparent logo pixels and add dark tile contrast
 * when the artwork is predominantly white/near-white on a light tile.
 * @param {HTMLImageElement} img
 */
function adjustLogoTileContrast(img) {
  if (!img || !img.classList || !img.classList.contains('logo-tile')) return;
  if (img.classList.contains('logo-tile-dark') || !img.complete || !img.naturalWidth) return;

  try {
    const size = 32;
    if (!logoTileProbeCanvas) {
      logoTileProbeCanvas = document.createElement('canvas');
      logoTileProbeCanvas.width = size;
      logoTileProbeCanvas.height = size;
    }
    const ctx = logoTileProbeCanvas.getContext('2d', { willReadFrequently: true });
    if (!ctx) return;

    ctx.clearRect(0, 0, size, size);
    ctx.drawImage(img, 0, 0, size, size);
    const { data } = ctx.getImageData(0, 0, size, size);

    const total = size * size;
    let transparentCount = 0;
    let visibleCount = 0;
    let lightCount = 0;
    let darkCount = 0;
    let lumSum = 0;

    for (let i = 0; i < data.length; i += 4) {
      const a = data[i + 3];
      if (a < 16) {
        transparentCount++;
        continue;
      }
      if (a >= 96) {
        visibleCount++;
        const lum = 0.299 * data[i] + 0.587 * data[i + 1] + 0.114 * data[i + 2];
        lumSum += lum;
        if (lum > 205) lightCount++;
        if (lum < 60) darkCount++;
      }
    }

    if (transparentCount <= total * 0.15 || visibleCount < 6) return;
    const avgLum = lumSum / visibleCount;
    if (lightCount / visibleCount > 0.68 && avgLum > 198 && darkCount / visibleCount < 0.15) {
      img.classList.add('logo-tile-dark');
    }
  } catch (_) {
    // External CDN images without CORS headers cannot be read via canvas; leave default tile styling.
  }
}

/**
 * Bind contrast detection for existing and lazy-loading `.logo-tile` images.
 * @param {ParentNode} root
 */
function initLogoTiles(root = document) {
  if (!root || typeof root.querySelectorAll !== 'function') return;
  const logos = root.querySelectorAll('img.logo-tile');
  logos.forEach((img) => {
    if (!img.dataset.logoTileBound) {
      img.dataset.logoTileBound = '1';
      img.addEventListener('load', () => adjustLogoTileContrast(img));
    }
    if (img.complete && img.naturalWidth > 0) {
      adjustLogoTileContrast(img);
    }
  });
}

// Export functions for use in other files (if module system is available)
if (typeof module !== 'undefined' && module.exports) {
  module.exports = {
    safeGetElementById,
    safeGetElementsById,
    createElement,
    toggleClasses,
    setElementVisibility,
    getLocalStorageItem,
    setLocalStorageItem,
    removeLocalStorageItem,
    getCurrentUrlParams,
    updateUrlParameter,
    updateUrlParameters,
    postJSON,
    getJSON,
    updateFavoriteButtonState,
    adjustLogoTileContrast,
    initLogoTiles,
  };
}