# Frequently Asked Questions

Before proceeding to the FAQ, here are the pages that you should read first:

- [Usage](../usage/usage.md)
- [IPTV Guide](../usage/iptv.md)
- [Config](../config.md)
- [Cloud Hosting](../cloud_hosting.md)

## Does JioTV Go support JioFiber / JioFiber Set-Top Box?

No. JioTV Go does not support JioFiber / JioFiber Set-Top Box. JioTV Go only supports JioTV from mobile application.

## How can I use JioTV Go on my TV?

You can use JioTV Go on your TV using the following methods:

Install JioTV Go on your Android TV using Termux or UserLand. Read the [Android TV](../usage/android_tv.md) page for more information.

## How can I access JioTV Go from another device (e.g. computer/TV/phone) in my local network?

Run the JioTV Go server with `--public` flag:

```sh
jiotv_go-linux-{arch} serve --public
```

Then find the IP address of your device with JioTV Go installed in your local network. You will have many tutorials on the internet on how to find the IP address of your device.

Now, on any device, access JioTV Go at `http://{ip_address}:5001/`. Replace `{ip_address}` with the IP address of your device.

## Can I host JioTV Go on a VPS or a cloud server?

Read the [Cloud Hosting](../cloud_hosting.md) page for more information.

## Can I host JioTV Go on a Home Server / Raspberry Pi?

Yes. Read the [Cloud Hosting](../cloud_hosting.md) page for more information.

## Why do I get error or blank in the player?

This error occurs when you have not logged in to JioTV Go or your session has expired. To fix this error, simply delete the `jiotv_credentials_v2.json` file and restart JioTV Go, then log in again.

## Does JioTV Go support catchup?

No. JioTV Go does not support catchup. Because I don't know how to implement it. If you know how to implement it, please open a pull request. I will be very grateful. See the [IPTV Guide](../usage/iptv.md#catchup) for more information. And [contributing](../contributing.md) page for more information about contributing.

## Why do I get buffering in the IPTV player?

Read the [Buffering issues on IPTV](./usage/iptv.md#buffering-issues-on-iptv-players) guide.

## Why do I see same resolution under quality options?

The two resolutions are same but with different bitrates.

If there are two same resolutions with different bitrates, higher bitrate will be selected based on your internet bandwidth/speed.

## How do I update JioTV Go?

Read the [Update command section](./usage/usage.md#2-update-command) in the [Usage](../usage/usage.md) page for more information.

## How do I update JioTV Go if I have installed it using Docker?

Simply pull the latest image from Docker Hub:

```sh
docker pull ghcr.io/jiotv-go/jiotv_go:latest
```

## How do I update JioTV Go if I have installed it using Termux?

Simply run the following command:

```sh
jiotv_go-linux-{arch} update
```

## How do I stop JioTV Go server?

Press `Ctrl + C` in the terminal where you have started JioTV Go.

## How do I sign in with Zee5 and watch Zee5 live channels?

Zee5 authentication is independent of JioTV: you can sign in to Zee5 only, JioTV only, or both together.

- **Web UI**: Click **Login** (or open the **Accounts** menu in the top bar), switch to the **Zee5** tab, enter either a mobile number or an email address, and verify the code.
- **CLI**: Run `jiotv_go login zee5` to sign in with mobile number or email OTP, or `jiotv_go login zee5 logout` to clear Zee5 credentials.

Zee5 live channels appear alongside other channels in the web guide and `/playlist.m3u` using Zee5's Android playback API (supporting free ad-supported Zee5 channels without a subscription as well as subscription channels with an active Zee5 account). When a channel such as a news channel exists on both platforms and JioTV is active, JioTV Go prefers the JioTV stream so duplicates do not clutter the list and shared free channels stream via JioTV. If you sign in with Zee5 only, Zee5 channels are listed directly so overlapping channels remain playable.

## What do "JioTV Subscription", "Zee5 Subscription", and "JioHotstar Subscription" badges mean?

Channels that require a paid pack on their respective platform display a `JioTV Subscription`, `Zee5 Subscription`, or `JioHotstar Subscription` pill on their card and warn before playback if your account may lack that entitlement. Use the **Hide channels requiring a separate subscription** checkbox (or `?sub=hide` on M3U playlists) to filter them out.

## How do I sign in with JioHotstar and which live channels are available?

JioHotstar authentication uses JioHotstar's web OTP API independently of JioTV and Zee5:

- **Web UI**: Click **Login** (or open the **Accounts** menu in the top bar), switch to the **JioHotstar** tab, enter your 10-digit Indian mobile number (`+91` optional), and verify the OTP.
- **CLI**: Run `jiotv_go login jiohotstar` to sign in with mobile OTP, or `jiotv_go login jiohotstar logout` to clear JioHotstar credentials.

JioHotstar exposes its 24×7 linear TV channels (including *Star Sports 1*, *Star Sports Hindi 1*, *Star Sports 2*, *Star Sports Select HD1/HD2*, *StarPlus*, *Star Bharat*, *Star Gold*, *Star Utsav*, regional *Star Vijay* / *Star Maa* / *Star Jalsha* / *Star Pravah* / *Star Suvarna* / *Asianet* channels, and live news channels). Overlapping channels (such as *News18* and *CNBC* feeds) prefer JioTV automatically when JioTV is signed in, while JioHotstar-only sign-in keeps all playable JioHotstar channels available. Note that JioHotstar's `/in/browse/category/star-sports-*` category pages and thematic 24×7 show/clip loops are excluded; only real linear broadcast TV channels (`/in/tv/<channel>/<id>/live/watch`, `content_type=live_tv`, plus `NEWS_LIVE`) are listed. If your account hits JioHotstar's concurrent device limit during OTP login, the web UI and CLI list your logged-in devices and let you pick which one to log out before completing sign-in.

## How do I Uninstall JioTV Go completely?

Simply delete all files related to JioTV Go. If you have installed JioTV Go using Docker, then delete the Docker image. If you have installed JioTV Go via pre-built binaries, then delete the binary file. 
