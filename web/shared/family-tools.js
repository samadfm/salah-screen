/* Salah Screen family helpers: a small QR code generator (SVG, no library) and
   browser side picture scaling for child profile pictures.
   SPDX-License-Identifier: AGPL-3.0-or-later */
(function (global) {
  'use strict';

  /* ---------- QR code: meant for short links (e.g. /track/?site=<id>); byte mode, ECC M, versions 1 to 40 ---------- */
  var ECC_PER_BLOCK = [-1, 10, 16, 26, 18, 24, 16, 18, 22, 22, 26, 30, 22, 22, 24, 24, 28, 28, 26, 26, 26, 26, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28];
  var NUM_BLOCKS = [-1, 1, 1, 1, 2, 2, 4, 4, 4, 5, 5, 5, 8, 9, 9, 10, 10, 11, 13, 14, 16, 17, 17, 18, 20, 21, 23, 25, 26, 28, 29, 31, 33, 35, 37, 38, 40, 43, 45, 47, 49];
  var FORMAT_BITS_M = 0;

  function rawModules(ver) {
    var result = (16 * ver + 128) * ver + 64;
    if (ver >= 2) {
      var n = Math.floor(ver / 7) + 2;
      result -= (25 * n - 10) * n - 55;
      if (ver >= 7) result -= 36;
    }
    return result;
  }
  function dataCodewords(ver) {
    return Math.floor(rawModules(ver) / 8) - ECC_PER_BLOCK[ver] * NUM_BLOCKS[ver];
  }
  function gfMultiply(x, y) {
    var z = 0;
    for (var i = 7; i >= 0; i--) {
      z = (z << 1) ^ ((z >>> 7) * 0x11D);
      z ^= ((y >>> i) & 1) * x;
    }
    return z;
  }
  function rsDivisor(degree) {
    var result = [], i, j;
    for (i = 0; i < degree - 1; i++) result.push(0);
    result.push(1);
    var root = 1;
    for (i = 0; i < degree; i++) {
      for (j = 0; j < result.length; j++) {
        result[j] = gfMultiply(result[j], root);
        if (j + 1 < result.length) result[j] ^= result[j + 1];
      }
      root = gfMultiply(root, 0x02);
    }
    return result;
  }
  function rsRemainder(data, divisor) {
    var result = divisor.map(function () { return 0; });
    data.forEach(function (b) {
      var factor = b ^ result.shift();
      result.push(0);
      divisor.forEach(function (coef, i) { result[i] ^= gfMultiply(coef, factor); });
    });
    return result;
  }
  function utf8Bytes(text) {
    var out = [], bytes = unescape(encodeURIComponent(text));
    for (var i = 0; i < bytes.length; i++) out.push(bytes.charCodeAt(i));
    return out;
  }
  function addEccAndInterleave(data, ver) {
    var numBlocks = NUM_BLOCKS[ver], eccLen = ECC_PER_BLOCK[ver];
    var raw = Math.floor(rawModules(ver) / 8), numShort = numBlocks - raw % numBlocks, shortLen = Math.floor(raw / numBlocks);
    var blocks = [], divisor = rsDivisor(eccLen);
    for (var i = 0, k = 0; i < numBlocks; i++) {
      var dat = data.slice(k, k + shortLen - eccLen + (i < numShort ? 0 : 1));
      k += dat.length;
      var ecc = rsRemainder(dat, divisor);
      if (i < numShort) dat.push(0);
      blocks.push(dat.concat(ecc));
    }
    var result = [];
    for (i = 0; i < blocks[0].length; i++) {
      blocks.forEach(function (block, j) {
        if (i !== shortLen - eccLen || j >= numShort) result.push(block[i]);
      });
    }
    return result;
  }
  function bit(x, i) { return ((x >>> i) & 1) !== 0; }

  function qrMatrix(text) {
    var bytes = utf8Bytes(text), ver, bits = [];
    for (ver = 1; ver <= 40; ver++) {
      var countBits = ver <= 9 ? 8 : 16;
      if (4 + countBits + 8 * bytes.length <= dataCodewords(ver) * 8) break;
    }
    if (ver > 40) throw new Error('Text is too long for a QR code');
    function push(value, length) { for (var i = length - 1; i >= 0; i--) bits.push((value >>> i) & 1); }
    push(4, 4);
    push(bytes.length, ver <= 9 ? 8 : 16);
    bytes.forEach(function (b) { push(b, 8); });
    var capacity = dataCodewords(ver) * 8;
    push(0, Math.min(4, capacity - bits.length));
    push(0, (8 - bits.length % 8) % 8);
    var data = [];
    for (var i = 0; i < bits.length; i += 8) {
      var v = 0;
      for (var j = 0; j < 8; j++) v = (v << 1) | bits[i + j];
      data.push(v);
    }
    for (var pad = 0xEC; data.length < dataCodewords(ver); pad ^= 0xEC ^ 0x11) data.push(pad);
    var codewords = addEccAndInterleave(data, ver);

    var size = ver * 4 + 17, modules = [], isFunction = [];
    for (var y = 0; y < size; y++) {
      modules.push(new Array(size).fill(false));
      isFunction.push(new Array(size).fill(false));
    }
    function setFunction(x, yy, dark) { modules[yy][x] = dark; isFunction[yy][x] = true; }
    function drawFinder(cx, cy) {
      for (var dy = -4; dy <= 4; dy++) for (var dx = -4; dx <= 4; dx++) {
        var dist = Math.max(Math.abs(dx), Math.abs(dy)), xx = cx + dx, yy = cy + dy;
        if (xx >= 0 && xx < size && yy >= 0 && yy < size) setFunction(xx, yy, dist !== 2 && dist !== 4);
      }
    }
    function drawAlignment(cx, cy) {
      for (var dy = -2; dy <= 2; dy++) for (var dx = -2; dx <= 2; dx++) setFunction(cx + dx, cy + dy, Math.max(Math.abs(dx), Math.abs(dy)) !== 1);
    }
    function alignmentPositions() {
      if (ver === 1) return [];
      var n = Math.floor(ver / 7) + 2;
      var step = ver === 32 ? 26 : Math.ceil((ver * 4 + 4) / (n * 2 - 2)) * 2;
      var result = [6];
      for (var pos = size - 7; result.length < n; pos -= step) result.splice(1, 0, pos);
      return result;
    }
    function drawFormatBits(mask) {
      var d = (FORMAT_BITS_M << 3) | mask, rem = d, i;
      for (i = 0; i < 10; i++) rem = (rem << 1) ^ ((rem >>> 9) * 0x537);
      var fb = ((d << 10) | rem) ^ 0x5412;
      for (i = 0; i <= 5; i++) setFunction(8, i, bit(fb, i));
      setFunction(8, 7, bit(fb, 6));
      setFunction(8, 8, bit(fb, 7));
      setFunction(7, 8, bit(fb, 8));
      for (i = 9; i < 15; i++) setFunction(14 - i, 8, bit(fb, i));
      for (i = 0; i < 8; i++) setFunction(size - 1 - i, 8, bit(fb, i));
      for (i = 8; i < 15; i++) setFunction(8, size - 15 + i, bit(fb, i));
      setFunction(8, size - 8, true);
    }
    function drawVersion() {
      if (ver < 7) return;
      var rem = ver, i;
      for (i = 0; i < 12; i++) rem = (rem << 1) ^ ((rem >>> 11) * 0x1F25);
      var vb = (ver << 12) | rem;
      for (i = 0; i < 18; i++) {
        var a = size - 11 + i % 3, b = Math.floor(i / 3);
        setFunction(a, b, bit(vb, i));
        setFunction(b, a, bit(vb, i));
      }
    }
    for (i = 0; i < size; i++) { setFunction(6, i, i % 2 === 0); setFunction(i, 6, i % 2 === 0); }
    drawFinder(3, 3); drawFinder(size - 4, 3); drawFinder(3, size - 4);
    var align = alignmentPositions();
    align.forEach(function (ax, ai) {
      align.forEach(function (ay, aj) {
        if ((ai === 0 && aj === 0) || (ai === 0 && aj === align.length - 1) || (ai === align.length - 1 && aj === 0)) return;
        drawAlignment(ax, ay);
      });
    });
    drawFormatBits(0);
    drawVersion();

    var idx = 0;
    for (var right = size - 1; right >= 1; right -= 2) {
      if (right === 6) right = 5;
      for (var vert = 0; vert < size; vert++) {
        for (j = 0; j < 2; j++) {
          var x = right - j, upward = ((right + 1) & 2) === 0, yy = upward ? size - 1 - vert : vert;
          if (!isFunction[yy][x] && idx < codewords.length * 8) {
            modules[yy][x] = bit(codewords[idx >>> 3], 7 - (idx & 7));
            idx++;
          }
        }
      }
    }
    function applyMask(mask) {
      for (var yy = 0; yy < size; yy++) for (var xx = 0; xx < size; xx++) {
        var invert;
        switch (mask) {
          case 0: invert = (xx + yy) % 2 === 0; break;
          case 1: invert = yy % 2 === 0; break;
          case 2: invert = xx % 3 === 0; break;
          case 3: invert = (xx + yy) % 3 === 0; break;
          case 4: invert = (Math.floor(xx / 3) + Math.floor(yy / 2)) % 2 === 0; break;
          case 5: invert = xx * yy % 2 + xx * yy % 3 === 0; break;
          case 6: invert = (xx * yy % 2 + xx * yy % 3) % 2 === 0; break;
          default: invert = ((xx + yy) % 2 + xx * yy % 3) % 2 === 0;
        }
        if (!isFunction[yy][xx] && invert) modules[yy][xx] = !modules[yy][xx];
      }
    }
    // A simple penalty score (long runs, 2 x 2 blocks, dark balance) picks the mask.
    function penalty() {
      var score = 0, dark = 0, a, b, run, prev;
      for (a = 0; a < size; a++) {
        for (var dir = 0; dir < 2; dir++) {
          run = 0; prev = null;
          for (b = 0; b < size; b++) {
            var cell = dir ? modules[b][a] : modules[a][b];
            if (cell === prev) { run++; if (run === 5) score += 3; else if (run > 5) score++; } else { prev = cell; run = 1; }
          }
        }
      }
      for (a = 0; a < size; a++) for (b = 0; b < size; b++) {
        if (modules[a][b]) dark++;
        if (a + 1 < size && b + 1 < size && modules[a][b] === modules[a][b + 1] && modules[a][b] === modules[a + 1][b] && modules[a][b] === modules[a + 1][b + 1]) score += 3;
      }
      var total = size * size;
      return score + Math.floor(Math.abs(dark * 20 - total * 10) / total) * 10;
    }
    var best = 0, bestScore = Infinity;
    for (var mask = 0; mask < 8; mask++) {
      applyMask(mask); drawFormatBits(mask);
      var p = penalty();
      if (p < bestScore) { best = mask; bestScore = p; }
      applyMask(mask);
    }
    applyMask(best); drawFormatBits(best);
    return modules;
  }

  // Returns an SVG element for the text. Built with DOM calls, never with HTML strings.
  function qrSvg(text, label) {
    var modules = qrMatrix(String(text)), n = modules.length, border = 4, d = [];
    for (var y = 0; y < n; y++) for (var x = 0; x < n; x++) {
      if (modules[y][x]) d.push('M' + (x + border) + ',' + (y + border) + 'h1v1h-1z');
    }
    var NS = 'http://www.w3.org/2000/svg', svg = document.createElementNS(NS, 'svg');
    svg.setAttribute('viewBox', '0 0 ' + (n + border * 2) + ' ' + (n + border * 2));
    svg.setAttribute('role', 'img');
    svg.setAttribute('aria-label', label || 'QR code');
    svg.setAttribute('shape-rendering', 'crispEdges');
    svg.setAttribute('class', 'qr-code');
    var bg = document.createElementNS(NS, 'rect');
    bg.setAttribute('width', String(n + border * 2)); bg.setAttribute('height', String(n + border * 2)); bg.setAttribute('fill', '#ffffff');
    var path = document.createElementNS(NS, 'path');
    path.setAttribute('d', d.join('')); path.setAttribute('fill', '#000000');
    svg.appendChild(bg); svg.appendChild(path);
    return svg;
  }

  /* ---------- profile picture: crop to a square and scale in the browser ---------- */
  var PICTURE_TYPES = ['image/png', 'image/jpeg', 'image/webp'];
  function scalePicture(file, size) {
    size = size || 512;
    return new Promise(function (resolve, reject) {
      if (!file || PICTURE_TYPES.indexOf(file.type) < 0) { reject(new Error('Choose a PNG, JPG or WEBP picture.')); return; }
      var reader = new FileReader();
      reader.onerror = function () { reject(new Error('Could not read that picture.')); };
      reader.onload = function () {
        var img = new Image();
        img.onerror = function () { reject(new Error('Could not open that picture.')); };
        img.onload = function () {
          var side = Math.min(img.naturalWidth, img.naturalHeight);
          if (!side) { reject(new Error('Could not open that picture.')); return; }
          var canvas = document.createElement('canvas');
          canvas.width = size; canvas.height = size;
          var ctx = canvas.getContext('2d');
          ctx.fillStyle = '#ffffff'; ctx.fillRect(0, 0, size, size);
          ctx.drawImage(img, (img.naturalWidth - side) / 2, (img.naturalHeight - side) / 2, side, side, 0, 0, size, size);
          canvas.toBlob(function (blob) { if (blob) resolve(blob); else reject(new Error('Could not scale that picture.')); }, 'image/jpeg', 0.85);
        };
        img.src = reader.result;
      };
      reader.readAsDataURL(file);
    });
  }

  global.SalahScreen = global.SalahScreen || {};
  global.SalahScreen.qrSvg = qrSvg;
  global.SalahScreen.qrMatrix = qrMatrix;
  global.SalahScreen.scalePicture = scalePicture;
})(typeof window !== 'undefined' ? window : globalThis);
