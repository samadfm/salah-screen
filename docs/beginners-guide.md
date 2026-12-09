# Beginner's guide: set up Salah Screen with no technical knowledge

This guide is for masjid volunteers, committee members and families. You do not need to know programming. Pick **one** of the 3 options below, follow the steps in order, and you will have a working prayer screen in about 20 minutes.

| Option | Best for | What you need | Cost |
|---|---|---|---|
| **A. Windows PC or mini PC** | Masjids and homes that already have a spare Windows computer | A Windows 10 or 11 computer and a TV or monitor | Free if you have a PC |
| **B. Raspberry Pi** | A small, quiet, low power box behind the TV that runs all year | Raspberry Pi 4 or 5 (2 GB or more), power supply, memory card (16 GB or more), HDMI cable | About NZ$100 to $150 |
| **C. Android TV box, smart TV or tablet** | Extra screens, when Salah Screen already runs on another device in the building | Any Android TV box, smart TV with a browser, or tablet | Free if you have one |

The **server** is the device that runs Salah Screen and keeps the settings. The **screen** is any TV or tablet that shows the prayer times. One device can be both.

---

## Option A: Windows PC or mini PC

### Step 1. Download 1 file
1. Make a new folder, for example `C:\SalahScreen`.
2. Open [windows-kiosk.bat](https://raw.githubusercontent.com/samadfm/salah-screen/main/install/windows-kiosk.bat), right click the page, choose **Save as**, and save it as `windows-kiosk.bat` in that folder.

That is the only file you need. The first time it runs, it downloads Salah Screen by itself, and every time after that it installs updates automatically.

### Step 2. Start it
1. Double click `windows-kiosk.bat`.
2. If Windows shows **Windows protected your PC**, click **More info**, then **Run anyway**. This appears because the program is new and not from the Microsoft Store.
3. If Windows Firewall asks, tick **Private networks** and click **Allow**. This lets phones on your Wi-Fi open the settings.
4. The prayer screen opens full screen. To leave full screen press `Alt + F4`.

### Step 3. Find the setup code
Open the folder `C:\SalahScreen\data` and open `setup-code.txt`. It contains a 12 digit number. You need it once.

### Step 4. Find the computer's address
1. Press the Windows key, type `cmd`, press Enter.
2. Type `ipconfig` and press Enter.
3. Look for **IPv4 Address**, for example `192.168.1.50`. Write it down.

Now go to **First setup from your phone** below.

### Step 5. Start it automatically every day
1. Press `Windows key + R`, type `shell:startup`, press Enter. A folder opens.
2. Right click `windows-kiosk.bat`, choose **Create shortcut**, and move the shortcut into that folder.
3. In **Settings > System > Power**, set **Screen** and **Sleep** to **Never** so the screen stays on.

---

## Option B: Raspberry Pi

### Step 1. Prepare the memory card
1. On any computer, download and open [Raspberry Pi Imager](https://www.raspberrypi.com/software/).
2. **Device:** choose your Raspberry Pi model.
3. **Operating system:** choose **Raspberry Pi OS (other)** then **Raspberry Pi OS Lite (64-bit)**.
4. **Storage:** choose your memory card.
5. Click **Next**, then **Edit settings**:
   * Set a **username** (for example `masjid`) and a **password**. Write them down.
   * Tick **Configure wireless LAN** and enter your Wi-Fi name and password (skip this if you use a network cable).
   * Set your **time zone**.
   * On the **Services** tab, tick **Enable SSH** with password.
6. Click **Save**, then **Yes** to write the card. Wait until it finishes.

### Step 2. Start the Raspberry Pi
1. Put the memory card in the Pi.
2. Connect the Pi to the TV with an HDMI cable, plug in a USB keyboard, then connect power.
3. Wait about 2 minutes. The TV shows a login prompt. Type the username and password you chose. (The password does not show while you type, that is normal.)

### Step 3. Install Salah Screen with 1 command
Type this exactly, then press Enter:

```bash
curl -fsSL https://raw.githubusercontent.com/samadfm/salah-screen/main/install/install-linux.sh | sudo bash -s -- --kiosk
```

It takes 5 to 15 minutes. At the end it shows:
* **Display** and **Admin** links with the Pi's address, for example `http://192.168.1.60:8080/admin/`
* A **setup code** with 12 digits

Write both down, then type `sudo reboot` and press Enter. After the restart the TV shows the prayer screen on its own, every time the Pi is switched on.

> Tip: instead of a keyboard you can do Step 2 and 3 from a laptop with `ssh masjid@raspberrypi.local`.

---

## Option C: Android TV box, smart TV or tablet as a screen

Salah Screen must already run on a server (Option A or B) in the same building.

1. On the TV box or tablet, open the web browser.
2. Type the display link, for example `http://192.168.1.60:8080/display/`.
3. To make it start by itself and stay full screen, install a kiosk browser app from the Play Store (search for *kiosk browser*), set its start page to the display link, and turn on **start on boot**.
4. In the device settings, turn off sleep or screen timeout.

---

## First setup from your phone

1. Connect your phone to the **same Wi-Fi** as the server.
2. Open the admin link, for example `http://192.168.1.50:8080/admin/`.
3. Type the **setup code** and choose a password with 10 or more characters. Keep it safe.
4. **Location** tab: type your city and tap it in the list. Latitude, longitude and time zone fill in.
5. **Prayer times** tab: choose the calculation method your masjid uses. If unsure, ask your imam. Common choices:
   * New Zealand, Australia, UK, Europe: **Muslim World League**
   * USA and Canada: **ISNA**
   * Pakistan, India, Bangladesh: **Karachi**, and set Asr to **Hanafi** if your community follows it
   * Gulf countries: **Umm al-Qura** or your country's method
6. Check **Today with these settings** against your masjid timetable. If a time is off by a minute or 2, use **Minute corrections**.
7. **General** tab: type the name, choose **Home** or **Masjid**, tap **Apply recommended settings for this mode**.
8. Tap **Save**. The screen updates within 1 minute.

### For masjids
* **Iqamah and Jumu'ah** tab: for each prayer choose *minutes after Adhan* (for example 15) or *fixed time* (for example 13:30). Add your Jumu'ah times, for example `13:15, 14:15`.
* **Slides** tab: tap **Add text slide** for a hadith, an announcement or donation details. Tap **Add image slide** to upload a poster or your donation QR code. Untick days to show a slide only on certain days, for example only on Friday.
* **Screen** tab: add a scrolling message, rename prayers in your language, and set the night clock.
* **General** tab: upload your masjid logo.

### Ramadan
On the **Screen** tab, **Ramadan mode** is set to *Automatic during the month of Ramadan* by default. In Ramadan the screen shows when Suhoor ends and when Iftar starts, with a live countdown. If your masjid stops Suhoor a few minutes before Fajr, enter that number in *Suhoor ends this many minutes before Fajr*. Choose *Always on* to test it before Ramadan, and use *Hijri date correction* on the Prayer times tab if Ramadan starts a day earlier or later in your country.

---

## Common questions

**The times are a few minutes different from our masjid timetable.**
Check the calculation method and Asr setting first. Then use Minute corrections. If your masjid has a printed timetable, you can paste it in **Prayer times > Fixed timetable**.

**My phone cannot open the admin page.**
Make sure the phone is on the same Wi-Fi as the server, not mobile data. On Windows, allow Salah Screen in Windows Firewall for private networks.

**The TV turns off after a while.**
Turn off sleep and screen saver in the TV or computer settings. Some TVs have an eco or auto power off setting.

**Does it need internet?**
Only for the weather and the city search. Prayer times are calculated on the screen and keep working without internet.

**I forgot the admin password.**
On Linux or Raspberry Pi run `sudo /opt/salah-screen/salah-screen -data /var/lib/salah-screen -reset-password && sudo systemctl restart salah-screen`. On Windows open Command Prompt in `C:\SalahScreen`, run `salah-screen-windows-amd64.exe -data data -reset-password`, restart the computer or program, and use the new setup code in `data\setup-code.txt`.

**How do I update it?**
You do not need to. Raspberry Pi and Linux installs check for updates every day, and on Windows every start of `windows-kiosk.bat` installs the newest version. Every download is checked against its published checksum before it is used.

**Is it really free?**
Yes. No subscription and no account. The code is open source under the AGPL v3 license, so it stays free for everyone.

Still stuck? [Open an issue](https://github.com/samadfm/salah-screen/issues) with a photo of the screen and what you tried.
