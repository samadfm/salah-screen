<div align="center">

# Salah Screen

**A free, open source prayer time screen for your home or your masjid.**
Turn any TV, monitor or tablet into a beautiful prayer display in a few minutes.
Runs on a Raspberry Pi, an old PC, Windows, macOS, Linux or Android. No subscription, no account, no tracking.

At home it also gives each child a **prayer tracker on their own phone**, with stars for every prayer and a weekly family board on the TV.

[![License: AGPL v3](https://img.shields.io/badge/License-AGPL_v3-blue.svg)](LICENSE)
![Runs on](https://img.shields.io/badge/runs%20on-Raspberry%20Pi%20%7C%20Linux%20%7C%20Windows%20%7C%20macOS%20%7C%20Android-0b7a5a)
![Offline](https://img.shields.io/badge/works-offline-0b7a5a)

**[Live demo](https://samadfm.github.io/salah-screen/display/)**  ·  **[Not technical? Start with the step by step beginner's guide](docs/beginners-guide.md)**  ·  [Family prayer tracker](#prayer-tracker-for-children)  ·  [Screenshots](#screenshots)  ·  [Install](#install)

<img src="docs/screenshots/home-family-panel.png" alt="Salah Screen at home showing prayer times and the family stars board for the week" width="440"> <img src="docs/screenshots/masjid.png" alt="Salah Screen in masjid mode showing Adhan and Iqamah times, Jumu'ah, weather and a scrolling message" width="440">

*Left: a home screen with the children's stars for the week. Right: a masjid screen with Adhan and Iqamah times.*

</div>

## Videos

| At home | In a masjid |
|---|---|
| [![Watch the home video](docs/videos/home-video.jpg)](docs/videos/home-explainer.mp4) | [![Watch the masjid video](docs/videos/masjid-video.jpg)](docs/videos/masjid-explainer.mp4) |
| Setup, adding children, the prayer tracker and the family stars on the TV | Setup, Adhan and Iqamah times, announcements and the masjid display |

Click a picture to play the video in GitHub's player.

## Why

Masjid display boxes usually cost money every month, need an account in someone else's cloud, and stop working when the internet drops. Many families also want the same screen at home, with when each prayer starts and ends.

Salah Screen is one small program that you own. It calculates prayer times on the screen itself, so it keeps working without internet, and you manage everything from your phone.

Most masjids already have a display, but most homes do not, even though almost every family has a spare TV, Android box or old laptop. Salah Screen turns that spare screen into a prayer screen, and helps children build the habit of salah with stars instead of reminders.

## Features

| For homes | For masjids |
|---|---|
| Large clock with Gregorian and Hijri dates | Adhan and Iqamah times, as minutes after Adhan or fixed times |
| When each prayer **starts and ends** | Jumu'ah with more than one khutbah time |
| Next prayer with a live countdown | Full screen **Please switch off your phone** reminder before Iqamah |
| Weather now and for the next 4 hours | Dark screen during Salah and Jumu'ah |
| Light by day, dark after Maghrib | Rotating slides: hadith, Quran verses, announcements, events |
| **Ramadan mode**: Suhoor and Iftar times with a live countdown | **Ramadan mode**: Suhoor (with optional imsak minutes) and Iftar countdown for the whole masjid |
| **Adhan sound** at the start time of each prayer, built in or your own recording | **Adhan sound** at each prayer time, with your own muezzin and a separate Fajr Adhan if you like |
| Dim **night clock** that saves power | Donation and Zakat slides with your QR code, Hajj and Umrah posters |
| Works on any TV, tablet or old monitor | Scrolling message bar, masjid name and logo |
| Slides for duas, surahs, tasbih reminders and family photos | Paste your own yearly timetable, including Iqamah times |
| **Children's prayer tracker** on their own iPhone or Android phone | **Several masjids on one server**, each with its own admin |
| On time or Qaza for each Fard prayer, plus Sunnah, Witr and Nafl such as Tahajjud and Duha | Admins get Edit or View rights for the masjids they look after |
| A star for every prayer and an attendance style history for each child | **Live preview** of every change before you save |
| A **parent dashboard** with scores, charts, streaks and a day by day sheet; children see stars, and the score only if you allow it | Each screen joins with one link, or one command on a Raspberry Pi |
| **Family stars board** on the TV for the whole week | Family details are never shown in masjid mode |

Mix them as you like: a home can show Iqamah times, and a masjid can show start and end times.

**Accurate prayer times anywhere in the world.** Built on the well tested [adhan-js](https://github.com/batoulapps/adhan-js) library with 12 calculation methods (Muslim World League, ISNA, Egypt, Karachi, Umm al-Qura, Dubai, Qatar, Kuwait, Singapore, Turkey, Tehran, Moonsighting Committee), standard or Hanafi Asr, high latitude rules for places like the UK and Canada, minute corrections and Hijri date correction. A masjid can also paste its own yearly timetable, including Iqamah times for each day.

## Screenshots

### Prayer tracker for children

Each child signs in once with the family code, their first name and a 6 digit PIN, then adds the page to their home screen like an app.

| Today on iPhone | After marking Fajr | My prayers | My profile | Today on Android |
|---|---|---|---|---|
| ![Child's today page on iPhone](docs/screenshots/child-today-iphone.png) | ![Fajr marked on time with a star](docs/screenshots/child-marked-iphone.png) | ![Attendance style history](docs/screenshots/child-my-prayers.png) | ![Profile with picture and display name](docs/screenshots/child-profile.png) | ![Child's today page on Android](docs/screenshots/child-today-android.png) |

| Parent: add children, family code and QR | Parent: prayer tracker dashboard |
|---|---|
| ![Family page in the admin console with the QR code](docs/screenshots/parent-family-setup.png) | ![Prayer tracker showing each child's prayers today](docs/screenshots/parent-prayer-tracker.png) |

### Home and masjid screens

| Home, daytime | Home, after Maghrib |
|---|---|
| ![Home mode during the day](docs/screenshots/home-day.png) | ![Home mode in the evening with dark theme](docs/screenshots/home-evening.png) |

| Masjid slides | Phone reminder before Iqamah |
|---|---|
| ![Masjid mode with a hadith slide](docs/screenshots/masjid-slide.png) | ![Please switch off your phone reminder](docs/screenshots/phone-reminder.png) |

| Several masjids on one server |
|---|
| ![Sites and admins page for several masjids](docs/screenshots/masjid-sites.png) |

| Night clock | Settings from your phone | Portrait screens |
|---|---|---|
| ![Dim night clock](docs/screenshots/night-clock.png) | ![Admin console on a phone](docs/screenshots/admin-phone.png) | ![Portrait layout](docs/screenshots/portrait.png) |

## Install

> **New to this?** The [beginner's guide](docs/beginners-guide.md) walks you through every click for a Windows PC, a Raspberry Pi or an Android TV, with no technical knowledge needed.

Pick the device that will run Salah Screen. Any screen on the same network can then show the display, and any phone can manage it.

### Raspberry Pi, Ubuntu or Debian (one command)

```bash
curl -fsSL https://raw.githubusercontent.com/samadfm/salah-screen/main/install/install-linux.sh | sudo bash
```

To also show the screen full screen on the same device every time it starts (perfect for a Raspberry Pi behind a TV):

```bash
curl -fsSL https://raw.githubusercontent.com/samadfm/salah-screen/main/install/install-linux.sh | sudo bash -s -- --kiosk
```

The installer prints your display link, your admin link and a 12 digit setup code.

### Docker

```bash
docker run -d --name salah -p 8080:8080 -v salah:/data --restart unless-stopped ghcr.io/samadfm/salah-screen
docker logs salah        # shows the setup code
```

To update a Docker install: `docker pull ghcr.io/samadfm/salah-screen && docker rm -f salah` and run the command above again. Your settings stay in the `salah` volume.

### Windows

1. Make a folder such as `C:\SalahScreen` and save [`windows-kiosk.bat`](https://raw.githubusercontent.com/samadfm/salah-screen/main/install/windows-kiosk.bat) into it (right click, Save as).
2. Double click `windows-kiosk.bat`. It downloads Salah Screen, checks the file, starts it and opens the display full screen in Microsoft Edge.
3. To start automatically, press `Win + R`, type `shell:startup` and put a shortcut to the .bat file there.

### Android TV box, smart TV or tablet

* **As a screen:** open `http://<server-ip>:8080/display/` in the browser, or in any kiosk browser app so it opens on boot.
* **As the server too:** install [Termux](https://termux.dev), download `salah-screen-android-arm64`, run it, then open `http://localhost:8080/display/`.

### macOS

Download `salah-screen-macos-arm64` (Apple silicon) or `salah-screen-macos-amd64` (Intel) from Releases, then run it in Terminal.

## First setup (2 minutes)

1. On your phone, open `http://<device-ip>:8080/admin/` (the installer shows the link).
2. Enter the 12 digit setup code and choose a password.
3. Search for your city. Location and time zone fill in automatically.
4. Choose **Home** or **Masjid**, press *Apply recommended settings*, then **Save**.

Every screen picks up the change within 1 minute.

## Several masjids on one server

One Salah Screen server can run many sites, for example all the masjids of a community, on a PC, a Raspberry Pi or a cloud server.

1. Log in to the admin console as the main admin and open the Sites and admins tab.
2. Add a site for each masjid. A new site starts in masjid mode with the location of the main site, and you can change everything for it.
3. Pick the site at the top of the admin page to set its location, Iqamah, Jumu'ah, slides and Adhan.
4. If a masjid wants its own admin, add one and give it Edit or View for that site only. The main admin can always change every site.
5. Put each screen on its site with the screen link shown for the site:
   * Raspberry Pi, Ubuntu or Debian: run the Linux screen command shown for the site. It installs only a full screen browser that starts at boot, no server.
   * Windows: download windows-screen.bat from the releases page, put the screen link in it and double click it.
   * Smart TV, tablet or Android box: open the screen link in the browser.

Screens work out the prayer times themselves and keep the last settings, so they keep running if the server or internet goes down for a while. For a cloud server, put it behind HTTPS (for example Caddy) and start it with `-allow-host your.domain -trust-proxy`.

## Family prayer tracker for children

### Home install

The person who installed Salah Screen is the parent. Sign in to `/admin/`, choose the home site, then open **Family**. Add each child with their first name and a colour. Salah Screen makes a six digit PIN; write it down and show it to that child once. Share the family code and child login link shown on the page. Open the link on the child's phone or tablet and choose **Add to Home screen**. The child signs in with the family code, first name and PIN and stays signed in for 365 days of use. The Family page also shows a QR code for the child link and a Print instructions button (one card per child, never the PIN). The child app has a menu with Today, My prayers (attendance view), My profile (picture, display name, age) and Sign out, plus Sunnah items, Witr and Nafl counters.

Use **Prayer tracker** for the parent dashboard: pick Today, 7 days, 30 days, 3 months or your own dates, see each child's score, streak and stars, a daily score chart, which prayer needs the most encouragement, and a day by day sheet. Tap any day to see it or correct it, or download the period as a CSV file. In Family, you can reset a PIN, sign out a child's devices, or remove a child. To show the children on the home display, turn on **Show children on the home screen**; it appears right away on the screen connected to the server, and for another screen you can either turn on **Show on every screen in this home** or copy a secret link for that screen.

The family is created automatically the first time you open Family for a home site. A masjid site does not show family tracking. Changing a home site to masjid hides its family data; changing it back makes that data available again.

### Optional separate family accounts

Cloud deployments can enable **Separate family accounts** under **Backup and security**. It is off by default. When off, `/family/` directs parents to the admin console. When on, the existing email and password family account pages are available.

Open `/track/?site=<site-id>` for the child tracker. On Android, use **Add to Home screen** from Chrome's browser menu. On iPhone or iPad, tap **Share**, then **Add to Home Screen** in Safari. Prayer entries can be queued on the device while offline and sync when it reconnects.

Family information stays in the server's `data/families` folder. Children are represented by a first name or nickname, an avatar colour and a PIN hash. The tracker does not request location, load weather services, send email, use analytics or contact third party services. Keep the family code and child PINs private.

On a home screen, a parent can turn on **Show children on the home screen**. The panel then appears on the display of the computer that runs Salah Screen, with no new link. **Show on every screen in this home** (off by default) shows it to any request for that home site, so anyone on the home Wi-Fi who opens the display link will see the children's first names and stars. **Copy link for one other screen** makes a secret link for one more screen; the key is stored as a hash, shown once, and **Stop old links** invalidates it. Pictures only appear if **Show profile pictures on the home screen** is on. The display picks up changes within 60 seconds. Family details never appear in masjid mode.

Prayer times are calculated on each phone. A child can log any prayer that has started, today or yesterday. On time is kept even after the prayer time ended (honour system) and the entry is marked as logged later so a parent can see and correct it; prayers that have not started are refused. The server still rejects a recorded time more than five minutes in the future or older than 36 hours. Parents can correct entries for any date from **Prayer tracker** in the admin console.

## Automatic updates

* **Raspberry Pi and Linux:** the installer adds a daily update check. New releases are downloaded, checked against their SHA256 checksum and installed, then the service restarts. To turn it off: `sudo systemctl disable --now salah-screen-update.timer`
* **Windows:** every time `windows-kiosk.bat` starts, it installs the newest checked release.
* **Docker:** pull the new image as shown above, or use any container auto update tool you trust.
* **Screens** reload themselves every night, so they always show the newest design.
* The admin console shows a notice when a new version is out.

## How it works

```
 Phone or laptop ──── /admin ────┐
                                 ▼
                      ┌──────────────────────┐
                      │  Salah Screen server │   one small program, about 8 MB
                      │  settings and images │   Pi, PC, Windows, Mac, Android
                      └──────────┬───────────┘
                                 │ /display
            ┌────────────────────┼────────────────────┐
            ▼                    ▼                    ▼
      TV in the hall      Screen at the door     Tablet at home
   (prayer times are calculated on each screen, so they keep running offline)
```

* Written in Go with no outside dependencies. The display and console are plain HTML and JavaScript.
* Settings live in one `config.json` file. Back up and restore from the console.
* Weather comes from [Open-Meteo](https://open-meteo.com), free with no API key.

## Security

Built to be safe on a shared network such as a masjid office or a house with tenants.

* No default password. Creating the admin needs the setup code that only the installer sees.
* Passwords stored as PBKDF2 SHA-256 hashes with 600,000 rounds. Repeated wrong passwords lock that address out, with longer waits each time.
* HttpOnly, SameSite Strict session cookies. Every change also needs a custom header, a matching Origin and a local Host header, so other websites and DNS rebinding cannot read or change your screen.
* Strict Content Security Policy, no inline scripts, and all text you enter is shown as plain text.
* Release files are published with SHA256 checksums, and the installer and updaters refuse any file that does not match.
* Uploads accept only PNG, JPG, WEBP and GIF images (up to 8 MB and 4096 x 4096 pixels, or 1 MB PNG, JPG and WEBP for child profile pictures) and MP3 or OGG audio (up to 8 MB), checked by their content and saved under random names.
* Runs as a dedicated unprivileged system user (`_salahscreen`) with a hardened systemd service, or as a non root Docker container.
* No analytics and no cloud accounts. Nothing leaves your network except the automatic update check on Linux and Windows installs and the browser requests for weather, city search and the logged in admin update notice.

Keep it on your local network. If you need to reach it from outside, use a VPN such as WireGuard or Tailscale instead of opening a port on your router. Forgot the password? On Linux run `sudo /opt/salah-screen/salah-screen -data /var/lib/salah-screen -reset-password && sudo systemctl restart salah-screen` (or `salah-screen -reset-password` if using `./data`).

## Content and copyright

The Raspberry Pi and Linux kiosk setup also installs the audio service (PipeWire) and turns the speaker on, so the Adhan can play. If you set up your own kiosk on Ubuntu Server or Raspberry Pi OS Lite, install pipewire, pipewire-pulse and wireplumber, otherwise the browser has no sound.

The built in Adhan recording is [Beautiful adhan.ogg](https://commons.wikimedia.org/wiki/File:Beautiful_adhan.ogg) by Adam synagda on Wikimedia Commons, released under CC0 (public domain). It was converted to MP3. You can replace it with your own recording in the admin console under Screen, Adhan sound.

Salah Screen ships no Quran translations or hadith collections, because most translations are copyrighted. Add your own text with its reference, and only use translations you are allowed to show.

## Build from source

```bash
git clone https://github.com/samadfm/salah-screen
cd salah-screen
go build -o salah-screen .        # Go 1.24 or newer
./salah-screen -listen :8080 -data ./data
```

| Flag | Default | Meaning |
|---|---|---|
| `-listen` | `:8080` | Address and port to serve on |
| `-data` | `./data` | Folder for settings and images |
| `-allow-host` | | Optional comma separated domain names allowed in the Host header |
| `-trust-proxy` | | Trust `X-Forwarded-Proto` from a reverse proxy |
| `-reset-password` | | Remove the admin password so a new one can be set |
| `-version` | | Print the version |

## Roadmap

* Arabic, Urdu, Turkish, Malay and other interface languages with right to left layout
* Several screens per masjid (men, women, entrance) with their own slides
* Eid prayer times
* Android TV app and a ready to flash Raspberry Pi image

Ideas and pull requests are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md).

## Help spread it

If this helps your family or your masjid, please **star the repo** and share it with your masjid committee, your local Islamic centre and your community groups. Every masjid that uses it saves money that can go to the community instead.

## License

[GNU AGPL v3](LICENSE). Free to use, change and share. If you run a changed version for others over a network, you must share your changes under the same license, so it stays free for every masjid. Prayer calculation by [adhan-js](https://github.com/batoulapps/adhan-js) (MIT).
