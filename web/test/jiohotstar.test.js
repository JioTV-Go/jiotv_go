const { readFileSync } = require('fs');

function flushPromises() {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

describe('JioHotstar frontend UI, login flow, and subscription badges', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    localStorage.clear();
    global.fetch = jest.fn();
    jest.clearAllMocks();
  });

  test('templates render JioHotstar badge, tab, and Accounts controls', () => {
    const channelListHtml = readFileSync('views/channel_list.html', 'utf8');
    const loginDialogHtml = readFileSync('views/login_dialog.html', 'utf8');
    const navbarHtml = readFileSync('views/navbar.html', 'utf8');

    expect(channelListHtml).toContain('JioTV Subscription');
    expect(channelListHtml).toContain('Zee5 Subscription');
    expect(channelListHtml).toContain('JioHotstar Subscription');

    expect(loginDialogHtml).toContain('tab-provider-jiohotstar');
    expect(loginDialogHtml).toContain('jiohotstar_phone');
    expect(loginDialogHtml).toContain('JioHotstar Mobile Number');
    expect(loginDialogHtml).toContain('jiohotstar_device_modal');
    expect(loginDialogHtml).toContain('grid-cols-3');

    expect(navbarHtml).toContain('/logout/jiohotstar');
    expect(navbarHtml).toContain("openLoginModal('jiohotstar')");
    expect(navbarHtml).toContain('IsJioHotstarLoggedIn');
  });

  test('initSubscriptionWarnings displays JioHotstar subscription notice', () => {
    document.body.innerHTML = `
      <a href="/play/jh_1540072843" class="card" data-channel-id="jh_1540072843" data-channel-name="TATA IPL TV" data-requires-subscription="true" data-subscription-provider="jiohotstar"></a>
      <div id="locked_channel_modal" class="modal">
        <p id="locked-channel-message"></p>
        <input id="locked-channel-suppress" type="checkbox" />
        <button id="locked-channel-cancel"></button>
        <button id="locked-channel-continue"></button>
        <button id="locked-channel-backdrop"></button>
      </div>
    `;

    window.eval(readFileSync('static/internal/utils.js', 'utf8'));
    window.initSubscriptionWarnings();

    document.querySelector('[data-channel-id="jh_1540072843"]').click();
    expect(document.getElementById('locked-channel-message').textContent).toBe(
      'TATA IPL TV may require a JioHotstar subscription. Playback may fail unless your account is entitled.'
    );
  });

  test('JioHotstar login flow submits phone OTP and verifies independently', async () => {
    document.body.innerHTML = `
      <details id="accounts-dropdown" open></details>
      <dialog id="login_modal">
        <button id="tab-provider-jiotv" class="tab tab-active"></button>
        <button id="tab-provider-zee5" class="tab"></button>
        <button id="tab-provider-jiohotstar" class="tab"></button>
        <div id="panel-provider-jiotv">
          <input id="number" value="9876543210" />
        </div>
        <div id="panel-provider-zee5" class="hidden">
          <input id="zee5_identifier" type="text" />
        </div>
        <div id="panel-provider-jiohotstar" class="hidden">
          <input id="jiohotstar_phone" type="tel" />
        </div>
      </dialog>
      <dialog id="verify_otp_modal">
        <label id="verify-otp-subtitle"></label>
        <input id="otp" value="" />
      </dialog>
      <dialog id="otp_success_modal"></dialog>
      <dialog id="otp_error_modal"><p id="otp-error-message"></p></dialog>
    `;

    const loginModal = document.getElementById('login_modal');
    const verifyModal = document.getElementById('verify_otp_modal');
    const successModal = document.getElementById('otp_success_modal');
    const errorModal = document.getElementById('otp_error_modal');
    [loginModal, verifyModal, successModal, errorModal].forEach((dlg) => {
      dlg.showModal = jest.fn(() => { dlg.open = true; });
      dlg.close = jest.fn(() => { dlg.open = false; });
    });
    window.login_modal = loginModal;
    window.verify_otp_modal = verifyModal;
    window.otp_success_modal = successModal;
    window.otp_error_modal = errorModal;

    window.eval(readFileSync('static/internal/utils.js', 'utf8'));
    window.eval(readFileSync('static/internal/index.js', 'utf8'));

    window.openLoginModal('jiohotstar');
    expect(document.getElementById('accounts-dropdown').open).toBe(false);
    expect(document.getElementById('panel-provider-jiohotstar').classList.contains('hidden')).toBe(false);
    expect(document.getElementById('panel-provider-jiotv').classList.contains('hidden')).toBe(true);
    expect(document.getElementById('panel-provider-zee5').classList.contains('hidden')).toBe(true);

    document.getElementById('jiohotstar_phone').value = '9876501234';
    global.fetch.mockResolvedValueOnce({ json: async () => ({ status: true }) });
    window.jioHotstarSendOTPClick();
    await flushPromises();

    expect(global.fetch).toHaveBeenCalledWith(
      '/login/jiohotstar/sendOTP',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ phone: '9876501234' }),
      })
    );
    expect(verifyModal.showModal).toHaveBeenCalled();

    document.getElementById('otp').value = '7419';
    global.fetch.mockResolvedValueOnce({ json: async () => ({ status: true, phone: '9876501234' }) });
    window.loginOTPVerifyClick();
    await flushPromises();

    expect(global.fetch).toHaveBeenCalledWith(
      '/login/jiohotstar/verifyOTP',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ phone: '9876501234', otp: '7419' }),
      })
    );
    expect(successModal.showModal).toHaveBeenCalled();
  });

  test('JioHotstar device_limit displays logged-in devices and posts selected device to logoutDevice', async () => {
    document.body.innerHTML = `
      <dialog id="login_modal"><div id="panel-provider-jiohotstar"><input id="jiohotstar_phone" value="9876501234" /></div></dialog>
      <dialog id="verify_otp_modal"><input id="otp" value="7419" /></dialog>
      <dialog id="jiohotstar_device_modal">
        <p id="jiohotstar-device-message"></p>
        <div id="jiohotstar-device-list"></div>
      </dialog>
      <dialog id="otp_success_modal"></dialog>
      <dialog id="otp_error_modal"><p id="otp-error-message"></p></dialog>
    `;

    ['login_modal', 'verify_otp_modal', 'jiohotstar_device_modal', 'otp_success_modal', 'otp_error_modal'].forEach((id) => {
      const dlg = document.getElementById(id);
      dlg.showModal = jest.fn(() => { dlg.open = true; });
      dlg.close = jest.fn(() => { dlg.open = false; });
      window[id] = dlg;
    });

    window.eval(readFileSync('static/internal/utils.js', 'utf8'));
    window.eval(readFileSync('static/internal/index.js', 'utf8'));
    window.openLoginModal('jiohotstar');

    global.fetch.mockResolvedValueOnce({
      json: async () => ({
        status: false,
        device_limit: true,
        message: 'Choose a device to log out',
        devices: [
          { device_name: 'Living Room TV', device_type: 'TV', session_id: 's1', device_id: 'd1' },
          { device_name: 'Old Pixel', device_type: 'MOBILE', device_status: '5 days ago', session_id: 's2', device_id: 'd2' },
        ],
      }),
    });

    window.loginOTPVerifyClick();
    await flushPromises();

    const deviceModal = document.getElementById('jiohotstar_device_modal');
    const listEl = document.getElementById('jiohotstar-device-list');
    expect(deviceModal.showModal).toHaveBeenCalled();
    expect(listEl.textContent).toContain('Living Room TV');
    expect(listEl.textContent).toContain('Old Pixel');

    const buttons = listEl.querySelectorAll('button');
    expect(buttons.length).toBe(2);

    global.fetch.mockResolvedValueOnce({ json: async () => ({ status: true, phone: '9876501234' }) });
    buttons[1].click();
    await flushPromises();

    expect(global.fetch).toHaveBeenLastCalledWith(
      '/login/jiohotstar/logoutDevice',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ session_id: 's2', device_id: 'd2' }),
      })
    );
    expect(document.getElementById('otp_success_modal').showModal).toHaveBeenCalled();
  });
});
