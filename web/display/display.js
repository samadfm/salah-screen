/* Salah Screen display logic. SPDX-License-Identifier: AGPL-3.0-or-later
   All text from the settings is inserted with textContent, never as HTML. */
(function () {
  'use strict';
  var M = window.SalahScreen;
  var cfg = M.withDefaults(null), source = 'default';
  var sched = null, minuteKey = '', dayKey = '';
  var slides = [], slideIdx = 0, slideTimer = null;
  var weatherData = null, weatherAt = 0;
  var familySummary = null, familyAt = 0, familyETag = '', familyLoading = false;
  var covered = false;

  function $(id) { return document.getElementById(id); }
  function el(tag, cls, text) { var e = document.createElement(tag); if (cls) e.className = cls; if (text != null) e.textContent = text; return e; }
  function safeImg(u) { return M.safeImg(u); }
  var screenParams = new URLSearchParams(location.search), familyKey = screenParams.get('family') || '';
  var familyCacheKey = 'salah-family-summary-' + (screenParams.get('site') || 'main');
  try { familySummary = JSON.parse(localStorage.getItem(familyCacheKey) || 'null'); } catch (_) { familySummary = null; }
  function name(k) { return (cfg.display.names && cfg.display.names[k]) || k; }

  var METHOD_NAMES = {
    MuslimWorldLeague: 'Muslim World League', NorthAmerica: 'ISNA (North America)', Egyptian: 'Egyptian Authority',
    Karachi: 'Univ. of Islamic Sciences, Karachi', UmmAlQura: 'Umm al-Qura, Makkah', Dubai: 'Dubai', Qatar: 'Qatar',
    Kuwait: 'Kuwait', Singapore: 'Singapore', Turkey: 'Diyanet, Turkey', Tehran: 'Tehran', MoonsightingCommittee: 'Moonsighting Committee'
  };

  /* ---------- settings ---------- */
  function applyConfig() {
    var d = cfg.display, b = document.body;
    b.classList.toggle('mode-masjid', cfg.site.mode === 'masjid');
    b.classList.toggle('mode-home', cfg.site.mode !== 'masjid');
    if (/^#[0-9a-fA-F]{6}$/.test(d.accent || '')) document.documentElement.style.setProperty('--accent', d.accent);
    document.title = cfg.site.name || 'Prayer Times';
    $('site').textContent = cfg.site.name || '';
    var logo = safeImg(cfg.site.logo);
    $('logo').hidden = !logo;
    if (logo) $('logo').src = logo; else $('logo').removeAttribute('src');
    var t = (d.ticker || '').trim();
    $('ticker').hidden = !t;
    $('tickerText').textContent = t;
    document.documentElement.style.setProperty('--tick-s', Math.max(15, t.length / 6) + 's');
    $('hint').hidden = source !== 'default';
    minuteKey = ''; dayKey = '';
    buildSlides(true);
    loadFamilySummary();
    renderHeaderWeather();
  }

  // Live preview inside the admin console: settings arrive from the parent page, nothing is saved.
  var previewMode = window.parent !== window && /[?&]preview=1/.test(location.search);
  if (previewMode) {
    window.addEventListener('message', function (ev) {
      if (ev.origin !== location.origin || !ev.data || ev.data.type !== 'salah-preview') return;
      try { cfg = M.withDefaults(ev.data.cfg); source = 'preview'; minuteKey = ''; dayKey = ''; applyConfig(); } catch (e) { if (window.console) console.error(e); }
    });
  }

  function reloadConfig() {
    if (previewMode && source === 'preview') return Promise.resolve();
    return M.loadConfig(M.siteFromUrl()).then(function (r) {
      if (!r.changed) return;
      cfg = r.cfg; source = r.source;
      applyConfig();
    }).catch(function (e) {
      if (window.console) console.error(e);
    });
  }

  /* ---------- table ---------- */
  function columns() {
    var d = cfg.display, cols = [{ key: 'name', label: 'Prayer', w: '1.1fr' }];
    cols.push({ key: 'start', label: d.showIqamah ? 'Adhan' : 'Starts', w: '1fr' });
    if (d.showIqamah) cols.push({ key: 'iqamah', label: 'Iqamah', w: '1fr' });
    if (d.showStartEnd) cols.push({ key: 'end', label: 'Ends', w: '1.3fr' });
    return cols;
  }

  function renderTable(now) {
    var d = cfg.display, cols = columns(), head = $('tableHead'), rowsEl = $('rows');
    var tpl = cols.map(function (c) { return c.w; }).join(' ');
    $('table').style.setProperty('--cols', tpl);
    head.textContent = '';
    cols.forEach(function (c) { head.appendChild(el('span', null, c.label)); });
    rowsEl.textContent = '';
    var cur = currentIndex(now);
    var endNotes = { fajr: 'at sunrise', dhuhr: 'when Asr begins', asr: 'at sunset', maghrib: 'when Isha begins', isha: '' };
    var count = 0;
    sched.rows.forEach(function (r, i) {
      var isJumuah = sched.isFriday && r.key === 'dhuhr' && sched.jumuah.length && d.showIqamah;
      var row = el('div', 'row');
      if (i === cur) row.classList.add('current');
      else if (r.end && now >= r.end) row.classList.add('passed');
      cols.forEach(function (c) {
        var cell = el('div');
        if (c.key === 'name') cell.textContent = isJumuah ? name('jumuah') : name(r.key);
        else if (c.key === 'start') cell.textContent = M.fmtTime(r.start, cfg);
        else if (c.key === 'iqamah') cell.textContent = isJumuah ? sched.jumuah.map(function (j) { return M.fmtTime(j, cfg); }).join(' · ') : M.fmtTime(r.iqamah, cfg);
        else if (c.key === 'end') {
          cell.className = 'muted';
          cell.textContent = M.fmtTime(r.end, cfg);
          var note = r.key === 'isha' && cfg.calc.ishaEnds !== 'fajr' ? 'middle of the night' : endNotes[r.key];
          if (r.key === 'isha' && cfg.calc.ishaEnds === 'fajr') note = 'at Fajr';
          if (note) cell.appendChild(el('span', 'sub', note));
        }
        row.appendChild(cell);
      });
      rowsEl.appendChild(row); count++;
      if (r.key === 'fajr' && d.showIqamah && !d.showStartEnd) {
        var sr = el('div', 'row info');
        cols.forEach(function (c, j) { sr.appendChild(el('div', null, j === 0 ? name('sunrise') : (c.key === 'start' ? M.fmtTime(sched.sunrise, cfg) : ''))); });
        rowsEl.appendChild(sr); count++;
      }
    });
    rowsEl.style.gridTemplateRows = 'repeat(' + count + ',minmax(0,1fr))';

    var src = sched.source === 'timetable' ? 'Masjid timetable' : (METHOD_NAMES[cfg.calc.method] || cfg.calc.method) + (cfg.calc.madhab === 'hanafi' ? ' · Asr Hanafi' : '');
    $('footLeft').textContent = src;
    var right = 'Sunrise ' + M.fmtTime(sched.sunrise, cfg) + '   Sunset ' + M.fmtTime(sched.sunset, cfg);
    if (d.showIqamah && sched.jumuah.length && !sched.isFriday) right += '   ' + name('jumuah') + ' ' + sched.jumuah.map(function (j) { return M.fmtTime(j, cfg); }).join(' · ');
    $('footRight').textContent = right;
  }

  function currentIndex(now) {
    for (var i = 0; i < sched.rows.length; i++) {
      var r = sched.rows[i];
      if (r.start && r.end && now >= r.start && now < r.end) return i;
    }
    return -1;
  }

  function nextJumuahAt(t) {
    for (var i = 0; i < sched.jumuah.length; i++) {
      if (sched.jumuah[i].getTime() > t) return sched.jumuah[i];
    }
    return null;
  }

  /* ---------- next prayer bar ---------- */
  function renderNext(now) {
    var d = cfg.display, bar = $('next'), right = $('nextRight');
    var t = now.getTime(), lbl, nm, target, soon = false;
    // waiting for an iqamah?
    var waiting = null;
    if (d.showIqamah) {
      sched.rows.forEach(function (r) {
        if (waiting || !r.start) return;
        if (sched.isFriday && r.key === 'dhuhr' && sched.jumuah.length) {
          var nj = nextJumuahAt(t);
          if (nj) {
            var waitStart = Math.min(r.start.getTime(), nj.getTime() - 30 * 60000);
            if (t >= waitStart && t < nj.getTime()) waiting = { r: r, iq: nj };
          }
          return;
        }
        if (r.iqamah && t >= r.start.getTime() && t < r.iqamah.getTime()) waiting = { r: r, iq: r.iqamah };
      });
    }
    function nextRowAfter(ms) {
      var found = null;
      sched.rows.forEach(function (r) {
        if (found || !r.start) return;
        if (sched.isFriday && r.key === 'dhuhr' && d.showIqamah && sched.jumuah.length) {
          var nj = nextJumuahAt(ms);
          var eff = nj && nj.getTime() < r.start.getTime() ? nj : r.start;
          if (eff.getTime() > ms) found = { r: r, at: eff, isJumuah: true };
          return;
        }
        if (r.start.getTime() > ms) found = { r: r, at: r.start, isJumuah: false };
      });
      return found;
    }
    if (waiting) {
      lbl = 'Iqamah'; nm = (sched.isFriday && waiting.r.key === 'dhuhr' ? name('jumuah') : name(waiting.r.key)) + '  ' + M.fmtTime(waiting.iq, cfg);
      target = waiting.iq; soon = true;
    } else {
      var nx = nextRowAfter(t);
      if (nx) {
        lbl = 'Next prayer';
        nm = (nx.isJumuah ? name('jumuah') : name(nx.r.key)) + '  ' + M.fmtTime(nx.at, cfg);
        target = nx.at;
      } else {
        lbl = 'Next prayer (tomorrow)'; nm = name('fajr') + '  ' + M.fmtTime(sched.tomorrowFajr, cfg); target = sched.tomorrowFajr;
      }
    }
    $('nextLbl').textContent = lbl;
    $('nextNm').textContent = nm;
    $('nextCd').textContent = (soon ? '' : '- ') + M.fmtCountdown(target.getTime() - t);
    bar.classList.toggle('iqamah-soon', soon);

    right.textContent = '';
    var cur = currentIndex(now);
    if (cur >= 0 && d.showStartEnd) {
      right.appendChild(document.createTextNode('Now: '));
      right.appendChild(el('b', null, name(sched.rows[cur].key)));
      right.appendChild(el('br'));
      right.appendChild(document.createTextNode('Ends at ' + M.fmtTime(sched.rows[cur].end, cfg)));
    } else if (sched.rows[0].start && t < sched.rows[0].start.getTime() && sched.prevIshaEnd && t < sched.prevIshaEnd.getTime() && d.showStartEnd) {
      right.appendChild(document.createTextNode('Now: '));
      right.appendChild(el('b', null, name('isha')));
      right.appendChild(el('br'));
      right.appendChild(document.createTextNode('Ends at ' + M.fmtTime(sched.prevIshaEnd, cfg)));
    } else if (!waiting && d.showIqamah) {
      var nx2 = nextRowAfter(t);
      var iq2 = nx2 ? (nx2.isJumuah ? nextJumuahAt(t) : nx2.r.iqamah) : sched.tomorrowFajrIqamah;
      if (iq2) right.textContent = 'Iqamah ' + M.fmtTime(iq2, cfg);
    } else if (cur < 0) right.textContent = 'Between prayers';
  }

  /* ---------- Ramadan: Suhoor ends at Fajr (minus imsak minutes), Iftar at Maghrib ---------- */
  function renderRamadan(now) {
    var r = cfg.ramadan || {}, box = $('ramadan');
    var on = r.mode === 'on' || (r.mode === 'auto' && M.hijriMonth(now, cfg) === 9);
    box.hidden = !on;
    if (!on || !sched.rows[0].start || !sched.rows[3].start || !sched.tomorrowFajr) return;
    var imsak = (Number(r.imsakMin) || 0) * 60000, t = now.getTime();
    var suhoor = new Date(sched.rows[0].start.getTime() - imsak), iftar = sched.rows[3].start;
    var nextSuhoor = new Date(sched.tomorrowFajr.getTime() - imsak);
    $('rmSuhoor').textContent = M.fmtTime(t < iftar.getTime() ? suhoor : nextSuhoor, cfg);
    $('rmIftar').textContent = M.fmtTime(iftar, cfg);
    var cd;
    if (t < suhoor.getTime()) cd = 'Suhoor ends in ' + M.fmtCountdown(suhoor - t);
    else if (t < iftar.getTime()) cd = 'Iftar in ' + M.fmtCountdown(iftar - t);
    else cd = 'Suhoor ends in ' + M.fmtCountdown(nextSuhoor - t);
    $('rmCd').textContent = cd;
  }

  /* ---------- overlays: silence phone, salah in progress, night clock ---------- */
  function congregations() {
    var list = [];
    sched.rows.forEach(function (r) {
      if (sched.isFriday && r.key === 'dhuhr' && sched.jumuah.length) {
        sched.jumuah.forEach(function (j) { list.push({ key: 'jumuah', at: j }); });
      } else if (r.iqamah) list.push({ key: r.key, at: r.iqamah });
    });
    return list;
  }

  function overlayState(now) {
    var a = cfg.alerts, t = now.getTime();
    if (cfg.display.showIqamah && a.silencePhone) {
      var list = congregations();
      for (var i = 0; i < list.length; i++) {
        var at = list[i].at.getTime();
        var before = (Number(a.silenceBeforeMin) || 0) * 60000;
        var during = (list[i].key === 'jumuah' ? (Number(a.jumuahBlackoutMin) || 40) : (Number(a.blackoutMin) || 0)) * 60000;
        if (t >= at - before && t < at) return { kind: 'silence', item: list[i] };
        if (t >= at && t < at + during) return { kind: 'salah', item: list[i] };
      }
    }
    if (cfg.night.enabled) {
      var s = M.hm(cfg.night.start), e = M.hm(cfg.night.end);
      if (s && e) {
        var p = M.zoneParts(now, cfg.location.tz), m = p.h * 60 + p.mi, sm = s[0] * 60 + s[1], em = e[0] * 60 + e[1];
        var on = sm <= em ? (m >= sm && m < em) : (m >= sm || m < em);
        if (on) return { kind: 'night' };
      }
    }
    return null;
  }

  function renderOverlay(st, now) {
    $('ovSilence').hidden = !st || st.kind !== 'silence';
    $('ovSalah').hidden = !st || st.kind !== 'salah';
    $('ovNight').hidden = !st || st.kind !== 'night';
    var isCovered = !!st;
    if (isCovered !== covered) {
      covered = isCovered;
      document.body.classList.toggle('covered', covered);
      if (covered) stopSlides(); else buildSlides(false);
    }
    if (!st) return;
    if (st.kind === 'silence') {
      $('ovSilenceSub').textContent = (st.item.key === 'jumuah' ? name('jumuah') : name(st.item.key)) + ' Iqamah in ' + M.fmtCountdown(st.item.at.getTime() - now.getTime());
    } else if (st.kind === 'salah') {
      $('ovSalahTitle').textContent = (st.item.key === 'jumuah' ? name('jumuah') : name(st.item.key)) + ' in progress';
      $('ovSalahClock').textContent = M.fmtTime(now, cfg);
    } else if (st.kind === 'night') {
      var txt = M.fmtTime(now, cfg), box = $('nightTime');
      var m = /^(.*?)\s?(AM|PM)$/.exec(txt);
      box.textContent = m ? m[1] : txt;
      if (m) box.appendChild(el('span', 'ap', m[2]));
      var k = Math.floor(Date.now() / 600000) % 9;
      box.style.transform = 'translate(calc(-50% + ' + [0, -3, 3, 0, -3, 3, 0, -3, 3][k] + 'vw),calc(-50% + ' + [0, 0, 0, -3, -3, -3, 3, 3, 3][k] + 'vh))';
    }
  }

  /* ---------- slides and weather panel ---------- */
  function slideActive(s, p) {
    if (!s || s.enabled === false) return false;
    if (Array.isArray(s.days) && s.days.length && s.days.indexOf(p.wd) < 0) return false;
    var today = p.y + '-' + String(p.m).padStart(2, '0') + '-' + String(p.d).padStart(2, '0');
    if (s.from && today < s.from) return false;
    if (s.to && today > s.to) return false;
    return true;
  }

  function fitSlideText(body, node) {
    var size = Math.max(parseFloat(getComputedStyle(body).fontSize) || 24, 18);
    body.style.fontSize = size + 'px';
    while (size < 180 && body.scrollHeight <= body.clientHeight) {
      size += 2;
      body.style.fontSize = size + 'px';
    }
    if (body.scrollHeight > body.clientHeight) {
      size -= 2;
      body.style.fontSize = size + 'px';
      while (size > 18 && body.scrollHeight > body.clientHeight) {
        size -= 2;
        body.style.fontSize = size + 'px';
      }
    }
    if (body.scrollHeight > body.clientHeight) {
      body.classList.add('slow-scroll');
    }
  }
  function startSlideText(node) {
    var body = node.querySelector('.s-body.slow-scroll');
    if (!body) return;
    var timer = setInterval(function () {
      if (!node.isConnected || !node.classList.contains('on')) { clearInterval(timer); return; }
      if (body.dataset.pause) return;
      var end = body.scrollHeight - body.clientHeight;
      if (body.scrollTop < end) body.scrollTop = Math.min(end, body.scrollTop + 1);
      else {
        body.dataset.pause = '1';
        setTimeout(function () { if (node.isConnected) body.scrollTop = 0; body.dataset.pause = ''; }, 1200);
      }
    }, 70);
  }

  function buildSlides(force) {
    var panel = $('panel'), p = M.zoneParts(new Date(), cfg.location.tz), d = cfg.display;
    var list = [];
    if (cfg.site.mode !== 'masjid' && familySummary && Array.isArray(familySummary.children) && familySummary.children.length) list.push({ type: 'family' });
    if (d.showWeather) list.push({ type: 'weather' });
    if (d.showSlides && Array.isArray(cfg.slides)) cfg.slides.forEach(function (s) { if (slideActive(s, p)) list.push(s); });
    var sig = JSON.stringify(list);
    if (!force && sig === panel.dataset.sig && slideTimer) return;
    panel.dataset.sig = sig;
    stopSlides();
    panel.textContent = '';
    panel.hidden = !list.length;
    slides = list.map(function (s) {
      var node = el('div', 'slide');
      if (s.type === 'family') { node.classList.add('family-stars'); renderFamilyStarsV2(node); }
      else if (s.type === 'weather') { node.classList.add('weather'); renderWeather(node); }
      else if (s.type === 'image') {
        node.classList.add('img');
        var src = safeImg(s.image);
        if (src) { var im = el('img'); im.src = src; im.alt = s.title || ''; node.appendChild(im); }
        if (s.title) node.appendChild(el('div', 's-src', s.title));
      } else if (s.type === 'image-text') {
        node.classList.add('image-text');
        var imSrc = safeImg(s.image);
        if (imSrc) { var imageNode = el('img', 'it-image'); imageNode.src = imSrc; imageNode.alt = s.title || ''; node.appendChild(imageNode); }
        var content = el('div', 'it-content');
        if (s.title) content.appendChild(el('div', 's-title', s.title));
        var textBody = el('div', 's-body', s.body || ''); textBody.dir = 'auto'; content.appendChild(textBody);
        if (s.source) content.appendChild(el('div', 's-src', s.source));
        node.appendChild(content);
      } else {
        if (s.title) node.appendChild(el('div', 's-title', s.title));
        var body = el('div', 's-body', s.body || '');
        body.dir = 'auto';
        if (/[؀-ۿ]/.test(s.body || '') && !/[A-Za-z]/.test(s.body || '')) body.classList.add('ar');
        node.appendChild(body);
        if (s.source) node.appendChild(el('div', 's-src', s.source));
      }
      panel.appendChild(node);
      var slideBody = node.querySelector('.s-body');
      if (slideBody) fitSlideText(slideBody, node);
      return { def: s, node: node };
    });
    slideIdx = 0;
    if (slides.length) { slides[0].node.classList.add('on'); startSlideText(slides[0].node); scheduleNext(); }
  }
  function stopSlides() { clearTimeout(slideTimer); slideTimer = null; }
  function scheduleNext() {
    if (slides.length < 2) return;
    var cur = slides[slideIdx].def, raw = Number(cur.duration) || Number(cfg.display.slideSeconds) || 30;
    var secs = cur.type === 'family' ? (Number(cfg.display.familySeconds) || 60) : cur.type === 'weather' ? (Number(cfg.display.weatherSeconds) || 60) : Math.min(Math.max(raw, 5), 3600);
    slideTimer = setTimeout(function () {
      slides[slideIdx].node.classList.remove('on');
      slideIdx = (slideIdx + 1) % slides.length;
      if (slides[slideIdx].def.type === 'family') loadFamilySummary(true);
      slides[slideIdx].node.classList.add('on');
      startSlideText(slides[slideIdx].node);
      scheduleNext();
    }, secs * 1000);
  }

  function renderFamilyStars(node) {
    node.appendChild(el('div', 's-title', 'This week'));
    var week = el('div', 'family-week');
    var days = el('div', 'family-days');
    ['M','T','W','T','F','S','S'].forEach(function (d) { days.appendChild(el('span', '', d)); });
    week.appendChild(days);
    familySummary.children.forEach(function (child) {
      var row = el('div', 'family-row');
      var nameNode = el('b', 'family-name family-color-' + child.colour, child.name); row.appendChild(nameNode);
      var circles = el('div', 'family-circles');
      (child.stars || []).forEach(function (count, i) {
        var day = el('span', 'family-day' + (child.extra && child.extra[i] ? ' extra' : ''));
        day.setAttribute('aria-label', String(count) + ' stars');
        for (var j = 0; j < 5; j++) day.appendChild(el('i', j < count ? 'filled' : ''));
        if (child.extra && child.extra[i]) day.appendChild(el('small', '', '★'));
        circles.appendChild(day);
      });
      row.appendChild(circles); row.appendChild(el('strong', 'family-total', String(child.total || 0) + ' ★')); week.appendChild(row);
      var today = el('div', 'family-today');
      ['Fajr','Zuhr','Asr','Maghrib','Isha'].forEach(function (label, i) {
        var status = (child.today || [])[i] || 'pending';
        var mark = el('span', 'prayer-mark ' + (status === 'on-time' ? 'on-time' : status === 'qaza' ? 'qaza' : 'pending'));
        mark.textContent = label; mark.setAttribute('aria-label', label + ': ' + (status === 'on-time' ? 'prayed on time' : status === 'qaza' ? 'prayed as qaza' : 'not prayed yet'));
        today.appendChild(mark);
      });
      var todayTotal = (child.today || []).filter(function (v) { return v === 'on-time' || v === 'qaza'; }).length;
      today.appendChild(el('span', 'today-stars', todayTotal + ' ★ today'));
      if (child.scoreToday != null && child.scoreWeek != null) today.appendChild(el('span', 'today-scores', Math.round(child.scoreToday) + '/100 today · ' + Math.round(child.scoreWeek) + '/100 week'));
      week.appendChild(today);
    });
    node.appendChild(week);
  }

  var familyPage = 0;
  function renderFamilyStarsV2(node) {
    node.textContent = '';
    node.appendChild(el('div', 's-title', 'Family prayers this week'));
    var children = familySummary.children || [], pages = Math.max(1, Math.ceil(children.length / 4));
    familyPage %= pages;
    var list = el('div', 'family-week'), visible = children.slice(familyPage * 4, familyPage * 4 + 4);
    list.style.setProperty('--family-count', visible.length || 1);
    visible.forEach(function (child) {
      var card = el('article', 'family-card');
      var heading = el('h2', 'family-name family-color-' + child.colour);
      if (child.photo) { var pic = el('img', 'family-photo'); pic.alt = ''; pic.src = '/api/family/screen/photo?site=' + encodeURIComponent(screenParams.get('site') || 'main') + '&i=' + familySummary.children.indexOf(child) + '&v=' + encodeURIComponent(child.photo) + (familyKey ? '&key=' + encodeURIComponent(familyKey) : ''); heading.appendChild(pic); }
      heading.appendChild(document.createTextNode(child.name));
      card.appendChild(heading);
      var today = el('div', 'family-prayers');
      ['Fajr','Zuhr','Asr','Maghrib','Isha'].forEach(function (label, i) {
        var status = (child.today || [])[i] || 'pending';
        var mark = el('div', 'prayer-mark ' + (status === 'on-time' ? 'on-time' : status === 'qaza' ? 'qaza' : 'pending'));
        mark.appendChild(el('span', 'prayer-star', '★'));
        mark.appendChild(el('b', 'prayer-label', label));
        mark.setAttribute('aria-label', label + ': ' + (status === 'on-time' ? 'on time' : status === 'qaza' ? 'qaza' : 'not prayed yet'));
        today.appendChild(mark);
      });
      card.appendChild(today);
      var days = el('div', 'family-child-week');
      ['M','T','W','T','F','S','S'].forEach(function (letter, i) {
        var day = el('div', 'week-day'), count = (child.stars || [])[i] || 0;
        day.appendChild(el('i', count > 0 ? 'filled' : ''));
        day.appendChild(el('small', '', letter));
        if (child.extra && child.extra[i]) day.classList.add('extra');
        days.appendChild(day);
      });
      card.appendChild(days);
      var earned = Math.min(5, Number(child.todayStars) || 0), stars = el('div', 'family-earned');
      stars.appendChild(el('span', 'earned-label', 'Today’s stars'));
      for (var s = 0; s < 5; s++) stars.appendChild(el('span', s < earned ? 'earned' : 'unearned', s < earned ? '★' : '☆'));
      stars.setAttribute('aria-label', earned + ' stars earned today');
      card.appendChild(stars);
      if (child.scoreToday != null && child.scoreWeek != null) card.appendChild(el('div', 'today-scores', Math.round(child.scoreToday) + ' / 100 today · ' + Math.round(child.scoreWeek) + ' / 100 this week'));
      list.appendChild(card);
    });
    node.appendChild(list);
    if (pages > 1) node.appendChild(el('div', 'family-page-label', 'Page ' + (familyPage + 1) + ' of ' + pages));
  }
  function loadFamilySummary(force) {
    if (cfg.site.mode === 'masjid') return;
    if (!familyLoading && (force || !familyAt || Date.now() - familyAt >= 50 * 1000)) {
      familyLoading = true;
      var url = '/api/family/screen?site=' + encodeURIComponent(screenParams.get('site') || 'main') + (familyKey ? '&key=' + encodeURIComponent(familyKey) : '');
      fetch(url, { cache: 'no-store', credentials: 'omit', headers: familyETag ? { 'If-None-Match': familyETag } : {} }).then(function (r) { if (r.status === 304) return null; if (r.status === 204) { if (familySummary) { familySummary = null; familyETag = ''; try { localStorage.removeItem(familyCacheKey); } catch (_) {} buildSlides(true); } familyAt = Date.now(); return null; } if (!r.ok) { if (r.status === 404) { familySummary = null; familyETag = ''; try { localStorage.removeItem(familyCacheKey); } catch (_) {} buildSlides(true); } throw Error('unavailable'); } familyETag = r.headers.get('ETag') || ''; return r.json(); }).then(function (summary) {
        familyAt = Date.now();
        if (!summary) return;
        familySummary = summary;
        try { localStorage.setItem(familyCacheKey, JSON.stringify(summary)); } catch (_) {}
        buildSlides(true);
      }).catch(function () {}).finally(function () { familyLoading = false; });
    }
  }

  var WMAP = { 0: ['Sunny', 'clear'], 1: ['Mostly sunny', 'clear'], 2: ['Partly cloudy', 'pcloud'], 3: ['Cloudy', 'cloud'], 45: ['Fog', 'fog'], 48: ['Fog', 'fog'],
    51: ['Light drizzle', 'rain'], 53: ['Drizzle', 'rain'], 55: ['Drizzle', 'rain'], 61: ['Light rain', 'rain'], 63: ['Rain', 'rain'], 65: ['Heavy rain', 'rain'],
    71: ['Light snow', 'snow'], 73: ['Snow', 'snow'], 75: ['Heavy snow', 'snow'], 80: ['Showers', 'rain'], 81: ['Showers', 'rain'], 82: ['Heavy showers', 'rain'],
    85: ['Snow showers', 'snow'], 86: ['Snow showers', 'snow'], 95: ['Thunderstorm', 'storm'], 96: ['Thunderstorm', 'storm'], 99: ['Thunderstorm', 'storm'] };
  function wicon(kind, day) {
    var NS = 'http://www.w3.org/2000/svg', svg = document.createElementNS(NS, 'svg');
    svg.setAttribute('viewBox', '0 0 24 24'); svg.setAttribute('class', 'wsvg');
    function add(tag, attrs) { var n = document.createElementNS(NS, tag); Object.keys(attrs).forEach(function (k) { n.setAttribute(k, attrs[k]); }); svg.appendChild(n); return n; }
    function cloud(c) { add('path', { d: 'M7.2 19h9.3a3.8 3.8 0 0 0 .3-7.58 5.6 5.6 0 0 0-10.78 1.2A3.3 3.3 0 0 0 7.2 19z', fill: c }); }
    function sun(cx, cy, r) { add('circle', { cx: cx, cy: cy, r: r, fill: '#f6a609' }); }
    function moon() { add('path', { d: 'M20 14.3A8 8 0 0 1 9.7 4 7.5 7.5 0 1 0 20 14.3z', fill: '#cbd5e1' }); }
    function lines(color, pts) { pts.forEach(function (p) { add('line', { x1: p[0], y1: p[1], x2: p[2], y2: p[3], stroke: color, 'stroke-width': 2.2, 'stroke-linecap': 'round' }); }); }
    if (kind === 'clear') { if (day) sun(12, 12, 5.5); else moon(); }
    else if (kind === 'pcloud') { if (day) sun(8.5, 8.5, 3.6); else add('path', { d: 'M11 5.5A4.4 4.4 0 0 1 6.4 3 3.9 3.9 0 1 0 11 8z', fill: '#cbd5e1' }); cloud('#9aa7b4'); }
    else if (kind === 'fog') { cloud('#9aa7b4'); lines('#9aa7b4', [[6, 21, 18, 21]]); }
    else if (kind === 'rain') { cloud('#8b98a6'); lines('#4ea8de', [[9, 19.8, 8, 22.4], [13, 19.8, 12, 22.4], [17, 19.8, 16, 22.4]]); }
    else if (kind === 'snow') { cloud('#8b98a6'); [9, 13, 17].forEach(function (x) { add('circle', { cx: x, cy: 21.2, r: 1.2, fill: '#bae6fd' }); }); }
    else if (kind === 'storm') { cloud('#8b98a6'); add('path', { d: 'M13 18l-3 4 .8-3H8l3-4-.8 3z', fill: '#f6a609' }); }
    else cloud('#9aa7b4');
    return svg;
  }
  function hourLabel(iso) { var h = parseInt(iso.substr(11, 2), 10); if (cfg.display.clock24) return h + ':00'; return ((h % 12) || 12) + ' ' + (h < 12 ? 'am' : 'pm'); }

  function renderWeather(node) {
    node = node || document.querySelector('.slide.weather');
    if (!node) return;
    node.textContent = '';
    var w = weatherData;
    if (!w || !w.current) { node.appendChild(el('div', 'w-err', w === false ? 'Weather unavailable' : 'Loading weather')); return; }
    var c = w.current, H = w.hourly, ci = WMAP[c.weather_code] || ['Cloudy', 'cloud'];
    var top = el('div', 'w-now'), ico = el('div', 'w-ico');
    ico.appendChild(wicon(ci[1], c.is_day)); top.appendChild(ico);
    top.appendChild(el('div', 'w-temp', Math.round(c.temperature_2m) + '°'));
    node.appendChild(top);
    node.appendChild(el('div', 'w-desc', ci[0]));
    node.appendChild(el('div', 'w-sub', 'Feels ' + Math.round(c.apparent_temperature) + '° · wind ' + Math.round(c.wind_speed_10m) + ' km/h'));
    var hours = el('div', 'w-hours');
    var idx = H.time.findIndex(function (t) { return t.substr(0, 13) === c.time.substr(0, 13); });
    if (idx < 0) idx = 0;
    for (var j = 1; j <= 4 && idx + j < H.time.length; j++) {
      var i = idx + j, k = (WMAP[H.weather_code[i]] || ['', 'cloud'])[1];
      var hr = el('div', 'w-hr');
      hr.appendChild(el('div', 'h', hourLabel(H.time[i])));
      var ic = el('div', 'i'); ic.appendChild(wicon(k, H.is_day ? H.is_day[i] : 1)); hr.appendChild(ic);
      hr.appendChild(el('div', 't', Math.round(H.temperature_2m[i]) + '°'));
      var pp = H.precipitation_probability ? H.precipitation_probability[i] : null;
      hr.appendChild(el('div', 'p', pp != null && pp >= 5 ? pp + '%' : ''));
      hours.appendChild(hr);
    }
    node.appendChild(hours);
  }

  function renderHeaderWeather() {
    var box = $('headerWeather');
    if (!box) return;
    box.textContent = '';
    box.hidden = !cfg.display.showWeather || !weatherData || !weatherData.current || !weatherData.daily;
    if (box.hidden) return;
    var c = weatherData.current, d = weatherData.daily;
    var icon = el('span', 'header-icon'); icon.appendChild(wicon((WMAP[c.weather_code] || ['', 'cloud'])[1], c.is_day));
    box.appendChild(el('span', 'header-low', d.temperature_2m_min && d.temperature_2m_min[0] != null ? Math.round(d.temperature_2m_min[0]) + '°' : ''));
    var current = el('span', 'header-current'); current.appendChild(icon); current.appendChild(el('strong', '', Math.round(c.temperature_2m) + '°')); box.appendChild(current);
    box.appendChild(el('span', 'header-high', d.temperature_2m_max && d.temperature_2m_max[0] != null ? Math.round(d.temperature_2m_max[0]) + '°' : ''));
  }

  function loadWeather(force) {
    if (!cfg.display.showWeather || covered) return;
    if (!force && Date.now() - weatherAt < 15 * 60000) return;
    weatherAt = Date.now();
    var L = cfg.location, tz = M.safeTimeZone(L.tz);
    var url = 'https://api.open-meteo.com/v1/forecast?latitude=' + encodeURIComponent(L.lat) + '&longitude=' + encodeURIComponent(L.lon) +
      '&current=temperature_2m,apparent_temperature,weather_code,wind_speed_10m,is_day&hourly=temperature_2m,weather_code,precipitation_probability,is_day&daily=temperature_2m_max,temperature_2m_min' +
      '&timezone=' + encodeURIComponent(tz) + '&forecast_days=2&wind_speed_unit=kmh';
    fetch(url).then(function (r) { return r.json(); }).then(function (j) { weatherData = j; renderWeather(); renderHeaderWeather(); })
      .catch(function () { if (!weatherData) { weatherData = false; renderWeather(); } });
  }

  /* ---------- main loop ---------- */
  var gregFmt = {};
  function tick() {
    try {
      var now = new Date(), tz = M.safeTimeZone(cfg.location.tz), p = M.zoneParts(now, tz);
      var mk = p.y + '-' + p.m + '-' + p.d + ' ' + p.h + ':' + p.mi;
      if (mk !== minuteKey) {
        minuteKey = mk;
        sched = M.schedule(cfg, now);
        var dk = p.y + '-' + p.m + '-' + p.d;
        if (dk !== dayKey) { dayKey = dk; buildSlides(false); }
      }
      checkAdhan(now);
      var st = overlayState(now);
      renderOverlay(st, now);
      if (st && st.kind === 'night') return; // nothing else to draw
      var minuteChanged = $('rows').dataset.mk !== mk;
      if (minuteChanged) { $('rows').dataset.mk = mk; renderTable(now); loadWeather(false); }
      var dark = cfg.display.theme === 'dark' || (cfg.display.theme === 'auto' && (now < sched.sunrise || now >= sched.sunset));
      document.body.classList.toggle('dark', dark);
      var t = M.fmtTime(now, cfg), clock = $('clock'), m = /^(\d+:\d+)\s?(AM|PM)?$/.exec(t);
      clock.textContent = m ? m[1] : t;
      if (cfg.display.showSeconds) clock.appendChild(el('span', 'sec', String(p.s).padStart(2, '0')));
      if (m && m[2]) clock.appendChild(el('span', 'ap', m[2]));
      if (Object.keys(gregFmt).length > 32) gregFmt = {};
      var gf = gregFmt[tz] || (gregFmt[tz] = new Intl.DateTimeFormat('en-GB', { timeZone: tz, weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' }));
      $('greg').textContent = gf.format(now);
      var maghrib = sched.rows[3].start;
      $('hijri').textContent = M.hijri(now, cfg, maghrib && now >= maghrib);
      $('loc').textContent = cfg.location.name || '';
      renderNext(now);
      renderRamadan(now);
      // daily refresh at 03:05 picks up new versions of this page
      if (p.h === 3 && p.mi === 5 && p.s === 0 && !st) location.reload();
    } catch (e) {
      if (window.console) console.error(e);
    }
  }

  /* ---------- Adhan audio at the start of each prayer ---------- */
  var adhanAudio = new Audio(), adhanDone = {}, adhanUnlocked = false;
  adhanAudio.preload = 'auto';
  function adhanSrc(key) {
    var a = cfg.adhan || {};
    return (key === 'fajr' && M.safeAudio(a.fajrSound)) || M.safeAudio(a.sound) || 'adhan.mp3';
  }
  function showAdhanTap(on) { $('adhanTap').hidden = !on; }
  function unlockAdhan() {
    if (adhanUnlocked) return;
    adhanAudio.src = adhanSrc('dhuhr'); adhanAudio.volume = 0;
    var p = adhanAudio.play();
    if (p && p.then) {
      p.then(function () { adhanAudio.pause(); adhanAudio.currentTime = 0; adhanUnlocked = true; showAdhanTap(false); })
        .catch(function () { showAdhanTap(!!(cfg.adhan && cfg.adhan.enabled)); });
    }
  }
  function playAdhan(key) {
    adhanAudio.pause();
    adhanAudio.src = adhanSrc(key);
    adhanAudio.volume = Math.min(1, Math.max(0, (Number(cfg.adhan.volume) || 80) / 100));
    var p = adhanAudio.play();
    if (p && p.catch) p.catch(function () { showAdhanTap(true); });
  }
  function checkAdhan(now) {
    var a = cfg.adhan;
    if (previewMode) return;
    if (!a || !a.enabled || !sched) return;
    var t = now.getTime();
    sched.rows.forEach(function (r) {
      if (r.key === 'sunrise' || !r.start || a[r.key] === false) return;
      var at = r.start.getTime(), id = r.key + r.start.toISOString();
      if (t >= at && t < at + 20000 && !adhanDone[id]) { adhanDone[id] = true; playAdhan(r.key); }
    });
  }
  // A tap or key press allows sound on TVs and browsers that block autoplay; a tap while the Adhan plays stops it.
  function onUserGesture() {
    if (!adhanAudio.paused && adhanAudio.volume > 0) { adhanAudio.pause(); return; }
    adhanUnlocked = false; unlockAdhan();
  }
  document.addEventListener('click', onUserGesture);
  document.addEventListener('keydown', onUserGesture);

  function loop() {
    var covered2 = false;
    try {
      tick();
      covered2 = covered && !$('ovNight').hidden;
    } finally {
      // once a minute at night, every second otherwise
      var n = new Date(), wait = covered2 ? (60 - n.getSeconds()) * 1000 - n.getMilliseconds() + 30 : 1000 - n.getMilliseconds() + 5;
      setTimeout(loop, Math.max(250, wait));
    }
  }

  reloadConfig().then(function () {
    try { applyConfig(); } catch (e) { if (window.console) console.error(e); }
    if (cfg.adhan && cfg.adhan.enabled && !previewMode) unlockAdhan();
    if (previewMode) window.parent.postMessage({ type: 'salah-preview-ready' }, location.origin);
    loop();
    loadWeather(true);
  });
  setInterval(function () { reloadConfig(); }, 60000);
  setInterval(loadFamilySummary, 60000);
  setInterval(function () { if (!familySummary || !familySummary.children || familySummary.children.length <= 4) return; familyPage++; var node = document.querySelector('.slide.family-stars.on'); if (node) renderFamilyStarsV2(node); }, 12000);
  if ('wakeLock' in navigator) {
    var wl = function () { navigator.wakeLock.request('screen').catch(function () { }); };
    wl(); document.addEventListener('visibilitychange', wl);
  }
})();
