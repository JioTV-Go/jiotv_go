const { readFileSync } = require('fs');

function flushPromises() {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

describe('Zee5 frontend UI, login flow, and subscription badges', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    localStorage.clear();
    global.fetch = jest.fn();
    jest.clearAllMocks();
  });

  test('templates render provider-specific subscription badges and Zee5 auth controls', () => {
    const channelListHtml = readFileSync('views/channel_list.html', 'utf8');
    const loginDialogHtml = readFileSync('views/login_dialog.html', 'utf8');
    const navbarHtml = readFileSync('views/navbar.html', 'utf8');

    expect(channelListHtml).toContain('JioTV Subscription');
    expect(channelListHtml).toContain('Zee5 Subscription');
    expect(channelListHtml).toContain('data-subscription-provider="{{$channel.SubscriptionProvider}}"');

    expect(loginDialogHtml).toContain('tab-provider-zee5');
    expect(loginDialogHtml).toContain('zee5_identifier');
    expect(loginDialogHtml).toContain('Mobile Number or Email');
    expect(loginDialogHtml).not.toContain('zee5-mode-mobile');
    expect(loginDialogHtml).not.toContain('zee5-mode-email');

    expect(navbarHtml).toContain('/logout/zee5');
    expect(navbarHtml).toContain("openLoginModal('zee5')");
    expect(navbarHtml).toContain('id="accounts-dropdown"');
    expect(navbarHtml).toContain('z-[60]');
    expect(navbarHtml).toContain('IsJioLoggedIn');
    expect(navbarHtml).toContain('IsZee5LoggedIn');

    const channelListZIdx = channelListHtml.indexOf('z-30');
    expect(channelListZIdx).toBeGreaterThan(-1);
  });

  test('initSubscriptionWarnings distinguishes JioTV, Zee5, and fallback providers', () => {
    document.body.innerHTML = `
      <a href="/play/143" class="card" data-channel-id="143" data-channel-name="Star Plus" data-requires-subscription="true" data-subscription-provider="jiotv"></a>
      <a href="/play/zee5_zeecafe" class="card" data-channel-id="zee5_zeecafe" data-channel-name="Zee Cafe HD" data-requires-subscription="true" data-subscription-provider="zee5"></a>
      <a href="/play/custom1" class="card" data-channel-id="custom1" data-channel-name="Custom Locked" data-requires-subscription="true"></a>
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

    const msg = document.getElementById('locked-channel-message');
    const modal = document.getElementById('locked_channel_modal');
    const cancel = document.getElementById('locked-channel-cancel');

    document.querySelector('[data-channel-id="143"]').click();
    expect(msg.textContent).toBe('Star Plus may require a JioTV subscription. Playback may fail unless your account is entitled.');
    expect(modal.classList.contains('modal-open')).toBe(true);
    cancel.click();

    document.querySelector('[data-channel-id="zee5_zeecafe"]').click();
    expect(msg.textContent).toBe('Zee Cafe HD may require a Zee5 subscription. Playback may fail unless your account is entitled.');
    cancel.click();

    document.querySelector('[data-channel-id="custom1"]').click();
    expect(msg.textContent).toBe('Custom Locked may require a separate subscription. Playback may fail unless your account is entitled.');
  });

  test('Zee5 login supports both mobile OTP and email OTP from one unified input independently of JioTV', async () => {
    document.body.innerHTML = `
      <details id="accounts-dropdown" open></details>
      <dialog id="login_modal">
        <button id="tab-provider-jiotv" class="tab tab-active"></button>
        <button id="tab-provider-zee5" class="tab"></button>
        <div id="panel-provider-jiotv">
          <input id="number" value="9876543210" />
        </div>
        <div id="panel-provider-zee5" class="hidden">
          <label id="zee5-identifier-label"></label>
          <input id="zee5_identifier" type="text" />
          <p id="zee5-identifier-hint"></p>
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

    // Open Zee5 tab and confirm Accounts dropdown closes cleanly
    window.openLoginModal('zee5');
    expect(document.getElementById('accounts-dropdown').open).toBe(false);
    expect(loginModal.showModal).toHaveBeenCalled();
    expect(document.getElementById('panel-provider-zee5').classList.contains('hidden')).toBe(false);
    expect(document.getElementById('panel-provider-jiotv').classList.contains('hidden')).toBe(true);

    // Submit mobile number via unified input
    document.getElementById('zee5_identifier').value = '9876501234';
    global.fetch.mockResolvedValueOnce({ json: async () => ({ status: true }) });
    window.zee5SendOTPClick();
    await flushPromises();
    expect(global.fetch).toHaveBeenCalledWith(
      '/login/zee5/sendOTP',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ identifier: '9876501234' }),
      })
    );

    // Submit email via the same unified input without switching modes
    document.getElementById('zee5_identifier').value = 'viewer@example.com';
    global.fetch.mockResolvedValueOnce({ json: async () => ({ status: true }) });
    window.zee5SendOTPClick();
    await flushPromises();

    expect(global.fetch).toHaveBeenCalledWith(
      '/login/zee5/sendOTP',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ identifier: 'viewer@example.com' }),
      })
    );
    expect(verifyModal.showModal).toHaveBeenCalled();

    // Verify 4-digit OTP submits to /login/zee5/verifyOTP
    document.getElementById('otp').value = '8392';
    global.fetch.mockResolvedValueOnce({ json: async () => ({ status: true, identifier: 'viewer@example.com' }) });
    window.loginOTPVerifyClick();
    await flushPromises();

    expect(global.fetch).toHaveBeenCalledWith(
      '/login/zee5/verifyOTP',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ identifier: 'viewer@example.com', otp: '8392' }),
      })
    );
    expect(successModal.showModal).toHaveBeenCalled();

    // Switch back to JioTV and verify existing endpoint remains intact
    window.selectLoginProvider('jiotv');
    global.fetch.mockResolvedValueOnce({ json: async () => ({ status: true }) });
    window.loginOTPClick();
    await flushPromises();
    expect(global.fetch).toHaveBeenCalledWith(
      '/login/sendOTP',
      expect.objectContaining({
        body: JSON.stringify({ number: '+919876543210' }),
      })
    );
  });

  test('updateEPG uses absolute Zee5 episodePoster URLs directly and preserves relative jtvposter paths', () => {
    jest.useFakeTimers();
    document.body.innerHTML = `
      <div id="epg_parent">
        <img id="episodePoster" />
        <h2 id="showname"></h2>
        <p id="description"></p>
        <div id="keywords"></div>
        <span id="countdown_hour"><span id="e_hour"></span></span>
        <span id="countdown_minute"><span id="e_minute"></span></span>
        <span id="e_second"></span>
      </div>
    `;

    // Re-evaluate epg.js cleanly against mocked URL via play route
    window.history.pushState({}, '', '/play/zee5_0-9-bigmagic');
    window.updateNowPlayingDescription = jest.fn();
    global.fetch.mockResolvedValue({
      ok: true,
      json: async () => ({ epg: [], result: [] }),
    });
    window.eval(readFileSync('static/internal/utils.js', 'utf8'));
    window.eval(readFileSync('static/internal/epg.js', 'utf8'));

    const now = Date.now();
    window.updateEPG({
      epg: [
        {
          showname: 'Zee5 Show',
          description: 'Comedy',
          startEpoch: now - 60000,
          endEpoch: now + 60000,
          episodePoster: 'https://akamaividz2.zee5.com/image/upload/show.webp',
          keywords: ['Comedy'],
        },
      ],
    });
    expect(document.getElementById('episodePoster').src).toBe('https://akamaividz2.zee5.com/image/upload/show.webp');

    window.updateEPG({
      epg: [
        {
          showname: 'JioTV Show',
          description: 'Drama',
          startEpoch: now - 60000,
          endEpoch: now + 60000,
          episodePoster: 'jio-poster.jpg',
          keywords: ['Drama'],
        },
      ],
    });
    expect(document.getElementById('episodePoster').src).toBe('http://localhost/jtvposter/jio-poster.jpg');
    jest.clearAllTimers();
    jest.useRealTimers();
  });
});
