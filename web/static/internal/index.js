const search = (searchTerm) => {
  const channels = document.querySelectorAll('.card');

  // Update URL search parameter
  updateUrlParameter('search', searchTerm);

  channels.forEach((channel) => {
    const nameElement = channel.querySelector('.font-bold');
    if (nameElement) {
      const name = nameElement.textContent.toLowerCase();
      channel.style.display = name.includes(searchTerm.toLowerCase()) ? 'block' : 'none';
    }
  });
};

const init = () => {
  const searchInput = safeGetElementById('portexe-search-input');

  // Check for search parameter on page load
  const urlParams = getCurrentUrlParams();
  const searchParam = urlParams.get('search');

  if (searchParam && searchInput) {
    search(searchParam);
    searchInput.value = searchParam;
  }

  if (searchInput) {
    searchInput.addEventListener('keyup', (e) => {
      search(e.target.value);
    });
  }
};

// Call the init function to start the process
init();



const LOGIN_PROVIDERS = ["jiotv", "zee5", "jiohotstar"];

const OTP_PROMPT_CONFIG = {
  jiotv: {
    subtitle: "Enter the 6-digit code",
    placeholder: "543210",
  },
  zee5: {
    subtitle: "Enter the Zee5 OTP sent to your mobile or email",
    placeholder: "1234",
  },
  jiohotstar: {
    subtitle: "Enter the 4-digit JioHotstar OTP sent to your mobile",
    placeholder: "1234",
  },
};

let activeOTPProvider = "jiotv";

const selectLoginProvider = (provider) => {
  const normalized = LOGIN_PROVIDERS.includes(provider) ? provider : "jiotv";
  activeOTPProvider = normalized;

  LOGIN_PROVIDERS.forEach((name) => {
    const tab = safeGetElementById(`tab-provider-${name}`, true);
    const panel = safeGetElementById(`panel-provider-${name}`, true);
    const isActive = name === normalized;
    if (tab) {
      tab.classList.toggle("tab-active", isActive);
      tab.setAttribute("aria-selected", String(isActive));
    }
    if (panel) {
      panel.classList.toggle("hidden", !isActive);
    }
  });
};

const openLoginModal = (provider = "jiotv") => {
  const accountsDropdown = safeGetElementById("accounts-dropdown", true);
  if (accountsDropdown) {
    accountsDropdown.open = false;
  }
  selectLoginProvider(provider);
  const modal = safeGetElementById("login_modal", true);
  if (modal && typeof modal.showModal === "function") {
    modal.showModal(); // skipcq: JS-0125
  }
};

const showOTPError = (message) => {
  safeGetElementById("otp-error-message").textContent = message;
  otp_error_modal.showModal(); // skipcq: JS-0125
};

const openVerifyOTPModal = (provider) => {
  const normalized = LOGIN_PROVIDERS.includes(provider) ? provider : "jiotv";
  activeOTPProvider = normalized;
  const promptCfg = OTP_PROMPT_CONFIG[normalized];
  const subtitle = safeGetElementById("verify-otp-subtitle", true);
  const otpInput = safeGetElementById("otp", true);
  if (subtitle) {
    subtitle.textContent = promptCfg.subtitle;
  }
  if (otpInput) {
    otpInput.value = "";
    otpInput.placeholder = promptCfg.placeholder;
  }
  const loginModal = safeGetElementById("login_modal", true);
  if (loginModal && loginModal.open && typeof loginModal.close === "function") {
    loginModal.close();
  }
  verify_otp_modal.showModal(); // skipcq: JS-0125
};

const postOTPAction = (endpoint, payload, onSuccess, actionErrorMessage, networkErrorMessage) => {
  postJSON(endpoint, payload)
    .then((data) => {
      if (data.status) {
        onSuccess();
      } else {
        showOTPError(data.message || actionErrorMessage);
      }
    })
    .catch((err) => {
      console.log(err);
      showOTPError(networkErrorMessage);
    });
};

const loginOTPClick = () => {
  const numberElement = safeGetElementById("number");
  if (!numberElement) {
    return;
  }

  const number = numberElement.value;
  if (!number) {
    return;
  }

  postJSON("/login/sendOTP", { number: `+91${number}` })
    .then((data) => {
      if (data.status) {
        openVerifyOTPModal("jiotv");
      } else {
        showOTPError("We couldn’t send the OTP. Check your number and try again.");
      }
    })
    .catch((err) => {
      console.log(err);
      showOTPError("We couldn’t send the OTP. Check your connection and try again.");
    });
};

const zee5SendOTPClick = () => {
  const inputElement = safeGetElementById("zee5_identifier");
  if (!inputElement) {
    return;
  }

  const identifier = inputElement.value.trim();
  if (!identifier) {
    showOTPError("Please enter your Zee5 mobile number or email.");
    return;
  }

  postOTPAction(
    "/login/zee5/sendOTP",
    { identifier },
    () => openVerifyOTPModal("zee5"),
    "We couldn’t send the Zee5 OTP. Check your details and try again.",
    "We couldn’t send the Zee5 OTP. Check your connection and try again."
  );
};

const jioHotstarSendOTPClick = () => {
  const inputElement = safeGetElementById("jiohotstar_phone");
  if (!inputElement) {
    return;
  }

  const phone = inputElement.value.trim();
  if (!phone) {
    showOTPError("Please enter your JioHotstar mobile number.");
    return;
  }

  postOTPAction(
    "/login/jiohotstar/sendOTP",
    { phone },
    () => openVerifyOTPModal("jiohotstar"),
    "We couldn’t send the JioHotstar OTP. Check your number and try again.",
    "We couldn’t send the JioHotstar OTP. Check your connection and try again."
  );
};

const completeOTPVerification = () => {
  verify_otp_modal.close(); // skipcq: JS-0125
  const devModal = safeGetElementById("jiohotstar_device_modal", true);
  if (devModal && devModal.open && typeof devModal.close === "function") {
    devModal.close();
  }
  otp_success_modal.showModal(); // skipcq: JS-0125
};

const showJioHotstarDeviceModal = (message, devices) => {
  verify_otp_modal.close(); // skipcq: JS-0125
  const modal = safeGetElementById("jiohotstar_device_modal", true);
  const msgEl = safeGetElementById("jiohotstar-device-message", true);
  const listEl = safeGetElementById("jiohotstar-device-list", true);
  if (!modal || !listEl) {
    showOTPError(message || "JioHotstar device limit reached. Please log out a device.");
    return;
  }
  if (msgEl && message) {
    msgEl.textContent = message;
  }

  while (listEl.firstChild) {
    listEl.removeChild(listEl.firstChild);
  }

  devices.forEach((dev) => {
    const row = document.createElement("div");
    row.className = "flex items-center justify-between gap-3 rounded-box border border-base-300 bg-base-200 p-3";

    const info = document.createElement("div");
    info.className = "flex flex-col min-w-0";

    const title = document.createElement("span");
    title.className = "text-sm font-semibold truncate";
    const name = dev.device_name || "Logged-in Device";
    title.textContent = dev.device_type ? `${name} (${dev.device_type})` : name;
    info.appendChild(title);

    const metaParts = [];
    if (dev.device_location) metaParts.push(dev.device_location);
    if (dev.device_status) metaParts.push(dev.device_status);
    if (dev.is_active) metaParts.push("Active now");
    if (metaParts.length > 0) {
      const sub = document.createElement("span");
      sub.className = "text-xs text-base-content/60 truncate";
      sub.textContent = metaParts.join(" · ");
      info.appendChild(sub);
    }

    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "btn btn-xs btn-error btn-outline shrink-0";
    btn.textContent = "Log out";
    btn.addEventListener("click", () => {
      const allBtns = listEl.querySelectorAll("button");
      allBtns.forEach((b) => { b.disabled = true; });
      postJSON("/login/jiohotstar/logoutDevice", {
        session_id: dev.session_id || "",
        device_id: dev.device_id || "",
      })
        .then((res) => {
          if (res.status) {
            completeOTPVerification();
          } else if (res.device_limit && Array.isArray(res.devices)) {
            showJioHotstarDeviceModal(res.message, res.devices);
          } else {
            if (typeof modal.close === "function") modal.close();
            showOTPError(res.message || "Could not log out the selected JioHotstar device.");
          }
        })
        .catch(() => {
          allBtns.forEach((b) => { b.disabled = false; });
          if (typeof modal.close === "function") modal.close();
          showOTPError("We couldn’t log out the selected JioHotstar device. Check your connection and try again.");
        });
    });

    row.appendChild(info);
    row.appendChild(btn);
    listEl.appendChild(row);
  });

  if (typeof modal.showModal === "function") {
    modal.showModal();
  }
};

const loginOTPVerifyClick = () => {
  const otpElement = safeGetElementById("otp");
  if (!otpElement) {
    return;
  }

  const otp = otpElement.value.trim();
  if (!otp) {
    return;
  }

  if (activeOTPProvider === "zee5") {
    const identifierElement = safeGetElementById("zee5_identifier");
    const identifier = identifierElement ? identifierElement.value.trim() : "";
    if (!identifier) {
      return;
    }

    postOTPAction(
      "/login/zee5/verifyOTP",
      { identifier, otp },
      completeOTPVerification,
      "The Zee5 OTP is incorrect or expired. Try again.",
      "We couldn’t verify the Zee5 OTP. Check your connection and try again."
    );
    return;
  }

  if (activeOTPProvider === "jiohotstar") {
    const phoneElement = safeGetElementById("jiohotstar_phone");
    const phone = phoneElement ? phoneElement.value.trim() : "";
    if (!phone) {
      return;
    }

    postJSON("/login/jiohotstar/verifyOTP", { phone, otp })
      .then((data) => {
        if (data.status) {
          completeOTPVerification();
        } else if (data.device_limit && Array.isArray(data.devices)) {
          showJioHotstarDeviceModal(data.message, data.devices);
        } else {
          showOTPError(data.message || "The JioHotstar OTP is incorrect or expired. Try again.");
        }
      })
      .catch((err) => {
        console.log(err);
        showOTPError("We couldn’t verify the JioHotstar OTP. Check your connection and try again.");
      });
    return;
  }

  const numberElement = safeGetElementById("number");
  if (!numberElement) {
    return;
  }
  const number = numberElement.value;
  if (!number) {
    return;
  }

  postJSON("/login/verifyOTP", { number: `+91${number}`, otp })
    .then((data) => {
      if (data.status) {
        completeOTPVerification();
      } else {
        showOTPError("The OTP is incorrect or expired. Try again.");
      }
    })
    .catch((err) => {
      console.log(err);
      showOTPError("We couldn’t verify the OTP. Check your connection and try again.");
    });
};

if (typeof window !== "undefined") {
  window.selectLoginProvider = selectLoginProvider;
  window.openLoginModal = openLoginModal;
  window.loginOTPClick = loginOTPClick;
  window.zee5SendOTPClick = zee5SendOTPClick;
  window.jioHotstarSendOTPClick = jioHotstarSendOTPClick;
  window.loginOTPVerifyClick = loginOTPVerifyClick;
}
