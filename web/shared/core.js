/* Salah Screen shared logic: default settings, settings loading, prayer time engine.
   SPDX-License-Identifier: AGPL-3.0-or-later */
(function (global) {
  'use strict';

  var PRAYERS = ['fajr', 'sunrise', 'dhuhr', 'asr', 'maghrib', 'isha'];
  var SALAH = ['fajr', 'dhuhr', 'asr', 'maghrib', 'isha'];

  var DEFAULTS = {
    version: 1,
    site: { name: 'Prayer Times', mode: 'home', logo: '' },
    location: { name: 'Auckland, New Zealand', lat: -36.8485, lon: 174.7633, tz: 'Pacific/Auckland' },
    calc: {
      method: 'MuslimWorldLeague', madhab: 'shafi', highLat: 'auto',
      adjust: { fajr: 0, sunrise: 0, dhuhr: 0, asr: 0, maghrib: 0, isha: 0 },
      hijriOffset: 0, ishaEnds: 'midnight'
    },
    timetable: { use: false, csv: '' },
    iqamah: {
      fajr: { type: 'offset', value: 20 }, dhuhr: { type: 'offset', value: 15 },
      asr: { type: 'offset', value: 15 }, maghrib: { type: 'offset', value: 5 },
      isha: { type: 'offset', value: 15 }, jumuah: ['13:15'], roundTo: 0
    },
    display: {
      showStartEnd: true, showIqamah: false, showWeather: true, showSlides: false,
      theme: 'auto', accent: '#0b7a5a', clock24: false, showSeconds: true, orientation: 'auto',
      names: { fajr: 'Fajr', sunrise: 'Sunrise', dhuhr: 'Zuhr', asr: 'Asr', maghrib: 'Maghrib', isha: 'Isha', jumuah: "Jumu'ah" },
      ticker: '', slideSeconds: 30, familySeconds: 300, weatherSeconds: 60
    },
    alerts: { silencePhone: true, silenceBeforeMin: 2, blackoutMin: 10, jumuahBlackoutMin: 40 },
    night: { enabled: true, start: '22:30', end: '03:30' },
    ramadan: { mode: 'auto', imsakMin: 0 },
    adhan: { enabled: false, volume: 80, sound: '', fajrSound: '', fajr: true, dhuhr: true, asr: true, maghrib: true, isha: true },
    slides: []
  };

  // Settings for a masjid screen, applied when the mode is switched to masjid in the console.
  var MASJID_PRESET = {
    display: { showStartEnd: false, showIqamah: true, showWeather: true, showSlides: true },
    night: { enabled: false },
    adhan: { enabled: true }
  };

  function isObj(v) { return v && typeof v === 'object' && !Array.isArray(v); }
  function merge(base, over) {
    var out = Array.isArray(base) ? base.slice() : Object.assign({}, base);
    if (!isObj(over)) return out;
    Object.keys(over).forEach(function (k) {
      if (k === '__proto__' || k === 'constructor' || k === 'prototype') return;
      if (isObj(base[k]) && isObj(over[k])) out[k] = merge(base[k], over[k]);
      else if (over[k] !== undefined) out[k] = over[k];
    });
    return out;
  }
  function withDefaults(cfg) {
    // Work on a fresh copy so later edits to the result can never change the defaults themselves.
    var out = merge(JSON.parse(JSON.stringify(DEFAULTS)), cfg || {});
    if (!Array.isArray(out.slides)) out.slides = [];
    out.slides = out.slides.filter(isObj);
    if (!isObj(out.iqamah)) out.iqamah = JSON.parse(JSON.stringify(DEFAULTS.iqamah));
    if (!Array.isArray(out.iqamah.jumuah)) out.iqamah.jumuah = DEFAULTS.iqamah.jumuah.slice();
    return out;
  }

  function safeImg(u) {
    return typeof u === 'string' && (/^\/media\/[a-f0-9]{24}\.(png|jpg|webp|gif)$/.test(u) || /^data:image\/(png|jpeg|webp|gif);base64,/.test(u)) ? u : '';
  }

  // Adhan audio: an uploaded MP3 or OGG, an audio data URL (browser only mode), or empty for the built in recording.
  function safeAudio(u) {
    return typeof u === 'string' && (/^\/media\/[a-f0-9]{24}\.(mp3|ogg)$/.test(u) || /^data:audio\/(mpeg|mp3|ogg);base64,/.test(u)) ? u : '';
  }

  function validTimeZone(tz) {
    if (!tz || typeof tz !== 'string') return false;
    try { new Intl.DateTimeFormat('en-US', { timeZone: tz.trim() }); return true; }
    catch (e) { return false; }
  }

  function safeTimeZone(tz) {
    if (typeof tz === 'string' && validTimeZone(tz.trim())) return tz.trim();
    try { return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'; }
    catch (e) { return 'UTC'; }
  }

  /* ---------- settings storage: server first, this browser as fallback ---------- */
  var LS_KEY = 'salahscreen.config';
  // A screen picks its site with ?site=<id>; without it the main site is shown.
  function siteFromUrl() {
    var m = /[?&]site=([a-z0-9][a-z0-9-]{0,39})(?:&|$)/.exec(location.search);
    return m ? m[1] : '';
  }
  function lsKey(site) { return site && site !== 'main' ? LS_KEY + '.' + site : LS_KEY; }
  function readLocal(site) { try { return JSON.parse(localStorage.getItem(lsKey(site)) || 'null'); } catch (e) { return null; } }
  function writeLocal(cfg, site) { try { localStorage.setItem(lsKey(site), JSON.stringify(cfg)); } catch (e) { } }

  // Load settings from the server, falling back to the last copy kept in this browser.
  var lastEtag = null;
  function loadConfig(site) {
    var headers = lastEtag ? { 'If-None-Match': lastEtag } : {};
    var url = '../api/config' + (site ? '?site=' + encodeURIComponent(site) : '');
    return fetch(url, { headers: headers, cache: 'no-store' }).then(function (r) {
      if (r.status === 304) return { cfg: null, source: 'server', changed: false };
      if (!r.ok) throw new Error('no server');
      lastEtag = r.headers.get('ETag');
      return r.json().then(function (j) {
        writeLocal(j, site);
        return { cfg: withDefaults(j), source: 'server', changed: true };
      });
    }).catch(function () {
      var l = readLocal(site);
      return { cfg: withDefaults(l), source: l ? 'local' : 'default', changed: true };
    });
  }

  /* ---------- time zone helpers ---------- */
  var partFmt = {};
  function zoneParts(date, tz) {
    tz = safeTimeZone(tz);
    if (Object.keys(partFmt).length > 32) partFmt = {};
    var f = partFmt[tz] || (partFmt[tz] = new Intl.DateTimeFormat('en-US', {
      timeZone: tz, hourCycle: 'h23', year: 'numeric', month: 'numeric', day: 'numeric',
      hour: 'numeric', minute: 'numeric', second: 'numeric', weekday: 'short'
    }));
    var p = {};
    f.formatToParts(date).forEach(function (x) { p[x.type] = x.value; });
    var wd = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'].indexOf(p.weekday);
    return { y: +p.year, m: +p.month, d: +p.day, h: +p.hour % 24, mi: +p.minute, s: +p.second, wd: wd };
  }
  // The real instant for a wall clock time in a time zone.
  function zonedToUtc(y, m, d, h, mi, tz) {
    tz = safeTimeZone(tz);
    var guess = Date.UTC(y, m - 1, d, h, mi);
    for (var i = 0; i < 2; i++) {
      var p = zoneParts(new Date(guess), tz);
      var asUtc = Date.UTC(p.y, p.m - 1, p.d, p.h, p.mi);
      guess += Date.UTC(y, m - 1, d, h, mi) - asUtc;
    }
    return new Date(guess);
  }
  function addDays(y, m, d, n) { var t = new Date(Date.UTC(y, m - 1, d + n)); return [t.getUTCFullYear(), t.getUTCMonth() + 1, t.getUTCDate()]; }
  function hm(s) {
    var m = /^(\d{1,2}):(\d{2})$/.exec(String(s || '').trim());
    if (!m) return null;
    var h = +m[1], mi = +m[2];
    return h <= 23 && mi <= 59 ? [h, mi] : null;
  }

  /* ---------- prayer times for one local date ---------- */
  function adhanParams(cfg) {
    var A = global.adhan, c = cfg.calc;
    var fn = A.CalculationMethod[c.method] || A.CalculationMethod.MuslimWorldLeague;
    var p = fn();
    p.madhab = c.madhab === 'hanafi' ? A.Madhab.Hanafi : A.Madhab.Shafi;
    var lat = Number(cfg.location.lat) || 0, lon = Number(cfg.location.lon) || 0;
    if (c.highLat && c.highLat !== 'auto' && A.HighLatitudeRule[c.highLat]) p.highLatitudeRule = A.HighLatitudeRule[c.highLat];
    else if (A.HighLatitudeRule.recommended) p.highLatitudeRule = A.HighLatitudeRule.recommended(new A.Coordinates(lat, lon));
    return p;
  }

  var csvCache = { src: null, map: null };
  function parseTimetable(csv) {
    if (csvCache.src === csv) return csvCache.map;
    var map = {};
    String(csv || '').split(/\r?\n/).forEach(function (line) {
      var cols = line.split(/[,;\t]/).map(function (x) { return x.trim(); });
      if (cols.length < 7) return;
      var key = cols[0];
      if (!/^(\d{4}-)?\d{1,2}-\d{1,2}$/.test(key)) return; // header lines are skipped
      var parts = key.split('-').map(Number);
      key = parts.length === 3 ? parts[0] + '-' + parts[1] + '-' + parts[2] : parts[0] + '-' + parts[1];
      var row = {};
      PRAYERS.forEach(function (p, i) { row[p] = cols[i + 1]; });
      SALAH.forEach(function (p, i) { if (cols[7 + i]) row[p + 'Iqamah'] = cols[7 + i]; });
      map[key] = row;
    });
    csvCache = { src: csv, map: map };
    return map;
  }

  function calcPrayerTimes(cfg, y, m, d) {
    var A = global.adhan;
    var lat = Number(cfg.location.lat); if (!isFinite(lat) || lat < -90 || lat > 90) lat = 0;
    var lon = Number(cfg.location.lon); if (!isFinite(lon) || lon < -180 || lon > 180) lon = 0;
    return new A.PrayerTimes(new A.Coordinates(lat, lon), new Date(y, m - 1, d, 12), adhanParams(cfg));
  }

  function dayTimes(cfg, y, m, d) {
    var tz = safeTimeZone(cfg.location.tz), out = { y: y, m: m, d: d, source: 'calc' };
    var row = null;
    if (cfg.timetable.use) {
      var map = parseTimetable(cfg.timetable.csv);
      row = map[y + '-' + m + '-' + d] || map[m + '-' + d] || null;
    }
    if (row) {
      out.source = 'timetable';
      var fallback = null;
      PRAYERS.forEach(function (p) {
        var t = hm(row[p]);
        if (t) out[p] = zonedToUtc(y, m, d, t[0], t[1], tz);
        else { fallback = fallback || calcPrayerTimes(cfg, y, m, d); out[p] = fallback[p]; }
      });
      SALAH.forEach(function (p) { var t = hm(row[p + 'Iqamah']); if (t) out[p + 'IqamahFixed'] = zonedToUtc(y, m, d, t[0], t[1], tz); });
    } else {
      var pt = calcPrayerTimes(cfg, y, m, d);
      PRAYERS.forEach(function (p) { out[p] = pt[p]; });
      out._pt = pt;
    }
    var adj = cfg.calc.adjust || {};
    PRAYERS.forEach(function (p) { if (out[p] && adj[p]) out[p] = new Date(out[p].getTime() + (Number(adj[p]) || 0) * 60000); });
    return out;
  }

  // Full schedule for the local day containing `now`, with start, end and iqamah per prayer.
  function schedule(cfg, now) {
    var tz = safeTimeZone(cfg.location.tz), p = zoneParts(now, tz);
    var today = dayTimes(cfg, p.y, p.m, p.d);
    var t1 = addDays(p.y, p.m, p.d, 1), y1 = addDays(p.y, p.m, p.d, -1);
    var tomorrow = dayTimes(cfg, t1[0], t1[1], t1[2]);
    var yesterday = dayTimes(cfg, y1[0], y1[1], y1[2]);
    function midnight(a, b) { // middle of the night between maghrib and next fajr
      if (!a.maghrib || !b.fajr) return b.fajr || a.maghrib || now;
      return new Date(a.maghrib.getTime() + (b.fajr.getTime() - a.maghrib.getTime()) / 2);
    }
    var ishaEnd = cfg.calc.ishaEnds === 'fajr' ? tomorrow.fajr : midnight(today, tomorrow);
    var prevIshaEnd = cfg.calc.ishaEnds === 'fajr' ? today.fajr : midnight(yesterday, today);
    var isFriday = p.wd === 5;
    var rows = SALAH.map(function (k) {
      var start = today[k];
      var end = { fajr: today.sunrise, dhuhr: today.asr, asr: today.maghrib, maghrib: today.isha, isha: ishaEnd }[k];
      return { key: k, start: start, end: end, iqamah: iqamahFor(cfg, k, start, today, p) };
    });
    var jumuahList = Array.isArray(cfg.iqamah.jumuah) ? cfg.iqamah.jumuah : [];
    var jumuah = jumuahList.map(function (s) { var t = hm(s); return t ? zonedToUtc(p.y, p.m, p.d, t[0], t[1], tz) : null; }).filter(Boolean);
    jumuah.sort(function (a, b) { return a.getTime() - b.getTime(); });
    return {
      parts: p, isFriday: isFriday, rows: rows, sunrise: today.sunrise, sunset: today.maghrib,
      source: today.source, jumuah: jumuah, prevIshaEnd: prevIshaEnd, yesterdayIsha: yesterday.isha,
      tomorrowFajr: tomorrow.fajr, tomorrowFajrIqamah: iqamahFor(cfg, 'fajr', tomorrow.fajr, tomorrow, null)
    };
  }

  function iqamahFor(cfg, k, start, day, parts) {
    if (day[k + 'IqamahFixed']) return day[k + 'IqamahFixed'];
    var rule = cfg.iqamah[k];
    if (!rule || !start) return null;
    if (rule.type === 'fixed') {
      var t = hm(rule.value);
      if (!t) return null;
      var fixed = zonedToUtc(day.y, day.m, day.d, t[0], t[1], safeTimeZone(cfg.location.tz));
      return fixed < start ? start : fixed; // never before the adhan
    }
    var ms = start.getTime() + (Number(rule.value) || 0) * 60000;
    var r = Number(cfg.iqamah.roundTo) || 0;
    if (r > 0) ms = Math.ceil(ms / (r * 60000)) * r * 60000;
    return new Date(ms);
  }

  /* ---------- formatting ---------- */
  var timeFmt = {};
  function fmtTime(date, cfg, opts) {
    if (!date) return '--';
    opts = opts || {};
    var tz = safeTimeZone(cfg.location.tz);
    if (Object.keys(timeFmt).length > 64) timeFmt = {};
    var key = tz + (cfg.display.clock24 ? 'H' : 'h') + (opts.seconds ? 's' : '');
    var f = timeFmt[key] || (timeFmt[key] = new Intl.DateTimeFormat('en-US', {
      timeZone: tz, hour: 'numeric', minute: '2-digit', second: opts.seconds ? '2-digit' : undefined,
      hour12: !cfg.display.clock24
    }));
    return f.format(date);
  }
  function fmtCountdown(ms) {
    if (ms < 0) ms = 0;
    var s = Math.floor(ms / 1000), h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60);
    s = s % 60;
    return (h ? h + ':' : '') + String(m).padStart(h ? 2 : 1, '0') + ':' + String(s).padStart(2, '0');
  }
  // Hijri month number (9 is Ramadan) for the local date, with the admin's day correction.
  function hijriMonth(now, cfg) {
    try {
      var p = zoneParts(now, cfg.location.tz), d = new Date(Date.UTC(p.y, p.m - 1, p.d + (Number(cfg.calc.hijriOffset) || 0), 12));
      return +new Intl.DateTimeFormat('en-u-ca-islamic-umalqura-nu-latn', { timeZone: 'UTC', month: 'numeric' }).format(d);
    } catch (e) { return 0; }
  }
  function hijri(now, cfg, afterMaghrib) {
    try {
      var p = zoneParts(now, cfg.location.tz);
      var shift = (Number(cfg.calc.hijriOffset) || 0) + (afterMaghrib ? 1 : 0);
      var d = new Date(Date.UTC(p.y, p.m - 1, p.d + shift, 12));
      return new Intl.DateTimeFormat('en-u-ca-islamic-umalqura', { timeZone: 'UTC', day: 'numeric', month: 'long', year: 'numeric' })
        .format(d).replace(/ AH$/, '') + ' AH';
    } catch (e) { return ''; }
  }

  global.SalahScreen = {
    PRAYERS: PRAYERS, SALAH: SALAH, DEFAULTS: DEFAULTS, MASJID_PRESET: MASJID_PRESET,
    merge: merge, withDefaults: withDefaults, safeImg: safeImg, safeAudio: safeAudio, validTimeZone: validTimeZone, safeTimeZone: safeTimeZone,
    loadConfig: loadConfig, siteFromUrl: siteFromUrl, readLocal: readLocal, writeLocal: writeLocal,
    zoneParts: zoneParts, zonedToUtc: zonedToUtc, hm: hm, schedule: schedule, dayTimes: dayTimes,
    fmtTime: fmtTime, fmtCountdown: fmtCountdown, hijri: hijri, hijriMonth: hijriMonth, parseTimetable: parseTimetable
  };
})(typeof window !== 'undefined' ? window : globalThis);
