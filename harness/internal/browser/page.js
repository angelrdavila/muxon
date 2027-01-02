// Runs beside the page in a world of its own, so the page can neither see nor change it.
(() => {
  if (globalThis.muxon) return;

  let changed = performance.now();
  let changes = 0;
  const watched = { subtree: true, childList: true, characterData: true, attributes: true };
  const observer = new MutationObserver((records) => {
    for (const record of records) {
      if (record.type === 'attributes' && record.attributeName === 'style') continue;
      changed = performance.now();
      changes++;
      for (const node of record.addedNodes) watchShadows(node);
    }
  });
  // An observer of the document does not see into shadow trees.
  const watchShadows = (root) => {
    if (root.shadowRoot) watch(root.shadowRoot);
    if (!root.querySelectorAll) return;
    for (const el of root.querySelectorAll('*')) if (el.shadowRoot) watch(el.shadowRoot);
  };
  const watch = (root) => {
    observer.observe(root, watched);
    watchShadows(root);
  };
  watch(document);

  const parent = (node) => node.assignedSlot ?? node.parentNode ?? node.host;
  const holds = (outer, inner) => {
    for (let node = inner; node; node = parent(node)) if (node === outer) return true;
    return false;
  };
  // meant reports whether a click on hit is one on el, also through its label.
  const meant = (el, hit) => hit && (holds(el, hit) || (el.labels && hit.closest?.('label')?.control === el));
  const frame = () => new Promise((resolve) => {
    requestAnimationFrame(() => resolve());
    setTimeout(resolve, 100);
  });
  const plain = (text) => (text ?? '').replace(/\s+/g, ' ').trim();
  const describe = (el) => ({ tag: el.localName ?? '', text: plain(el.innerText).slice(0, 80) });

  // name says which element something is wrong with, so that whoever wrote the page finds it.
  const name = (el, text = el.innerText ?? el.textContent) => ({
    tag: el.localName, id: el.id || '', classes: [...el.classList].join(' '), text: plain(text).slice(0, 60),
  });
  const shown = (el) => el.checkVisibility({ visibilityProperty: true, opacityProperty: true });
  const isPage = (el) => el === document.documentElement || el === document.body;
  const isText = (node) => node.nodeType === 3 && plain(node.data) !== '';
  // hasWords is false for text that only separates or decorates, such as a slash or an arrow.
  const hasWords = (node) => /[\p{L}\p{N}]/u.test(node.data);
  const textBoxes = (node) => {
    const range = document.createRange();
    range.selectNodeContents(node);
    return [...range.getClientRects()].filter((r) => r.width > 0 && r.height > 0);
  };
  // unseen are the elements whose text is never drawn where it stands, or not by the page.
  const unseen = 'script,style,noscript,template,textarea,select,title,desc,metadata,defs,symbol,clipPath,mask,pattern,marker';

  // transform returns by how much an element is drawn larger than its styles say, and whether
  // it is turned.
  const transform = (el) => {
    let all = { a: 1, b: 0, c: 0, d: 1 };
    const within = (m) => {
      all = { a: m.a * all.a + m.c * all.b, b: m.b * all.a + m.d * all.b, c: m.a * all.c + m.c * all.d, d: m.b * all.c + m.d * all.d };
    };
    if (el instanceof SVGGraphicsElement) {
      const { a, b, c, d } = el.getScreenCTM() ?? all;
      all = { a, b, c, d };
    }
    for (let node = el instanceof SVGGraphicsElement ? null : el; node; node = parent(node)) {
      if (!(node instanceof Element)) continue;
      const s = getComputedStyle(node);
      const numbers = s.transform.match(/-?[\d.]+(e-?\d+)?/g)?.map(Number) ?? [];
      if (s.transform.startsWith('matrix(')) within({ a: numbers[0], b: numbers[1], c: numbers[2], d: numbers[3] });
      if (s.transform.startsWith('matrix3d(')) within({ a: numbers[1], b: numbers[2], c: numbers[5], d: numbers[6] });
      const [x, y = x] = s.scale === 'none' ? [1] : s.scale.split(' ').map(Number);
      within({ a: x, b: 0, c: 0, d: y });
      if (s.rotate !== 'none') within({ a: 0.6, b: 0.8, c: -0.8, d: 0.6 });
    }
    return { scale: Math.sqrt(Math.abs(all.a * all.d - all.b * all.c)), turned: Math.abs(all.b) > 0.01 || Math.abs(all.c) > 0.01 };
  };

  // color returns red, green, blue and opacity of any color that CSS knows.
  const colors = new Map();
  const color = (css) => {
    if (!colors.has(css)) {
      const pen = new OffscreenCanvas(1, 1).getContext('2d');
      pen.fillStyle = css;
      pen.fillRect(0, 0, 1, 1);
      const [r, g, b, a] = pen.getImageData(0, 0, 1, 1).data;
      colors.set(css, [r, g, b, a / 255]);
    }
    return colors.get(css);
  };
  const over = (top, below) => [0, 1, 2].map((i) => top[i] * top[3] + below[i] * (1 - top[3]));
  const hex = (rgb) => '#' + rgb.map((v) => Math.round(v).toString(16).padStart(2, '0')).join('');
  const brightness = (rgb) => {
    const [r, g, b] = rgb.map((v) => (v / 255 <= 0.04045 ? v / 255 / 12.92 : ((v / 255 + 0.055) / 1.055) ** 2.4));
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  };
  // contrast is the contrast ratio of WCAG, from 1 to 21.
  const contrast = (a, b) => {
    const [dark, light] = [brightness(a), brightness(b)].sort((x, y) => x - y);
    return (light + 0.05) / (dark + 0.05);
  };

  // opacity returns the one of an element with all around it, and NaN if an effect changes its
  // colors in a way that can't be told.
  const opacity = (el) => {
    let all = 1;
    for (let node = el; node; node = parent(node)) {
      if (!(node instanceof Element)) continue;
      const s = getComputedStyle(node);
      if (s.filter !== 'none' || s.mixBlendMode !== 'normal') return NaN;
      all *= parseFloat(s.opacity);
    }
    return all;
  };

  // paint returns the color that an element has at a point, without its text. It is undefined
  // if that can't be told, as in a picture.
  const pictures = 'img,picture,canvas,video,iframe,object,embed,image,use,foreignObject,input,meter,progress';
  const paint = (el, x, y) => {
    if (el.matches(pictures)) return undefined;
    const s = getComputedStyle(el);
    const seen = opacity(el);
    if (Number.isNaN(seen)) return undefined;
    let css = s.backgroundColor, part = 1;
    if (el instanceof SVGGeometryElement) {
      const matrix = el.getScreenCTM();
      if (!matrix) return undefined;
      const { a, b, c, d, e, f } = matrix, size = a * d - b * c;
      if (!size) return undefined;
      const at = { x: (d * (x - e) - c * (y - f)) / size, y: (a * (y - f) - b * (x - e)) / size };
      const edge = s.stroke !== 'none' && el.isPointInStroke(at);
      css = edge ? s.stroke : s.fill;
      part = parseFloat(edge ? s.strokeOpacity : s.fillOpacity);
      if (css.startsWith('url')) return undefined;
      if (css === 'none') return [0, 0, 0, 0];
    } else if (s.backgroundImage !== 'none' || (s.backdropFilter ?? 'none') !== 'none') {
      return undefined;
    }
    const drawn = color(css);
    return [...drawn.slice(0, 3), drawn[3] * part * seen];
  };

  // stack returns what is drawn at a point of the window, the topmost first, also inside of
  // shadow trees.
  const stack = (x, y) => {
    const found = [];
    const visit = (root) => {
      for (const el of root.elementsFromPoint(x, y)) {
        if (el.getRootNode() !== root) continue;
        if (el.shadowRoot) visit(el.shadowRoot);
        found.push(el);
      }
    };
    visit(document);
    return found;
  };

  // boxes returns where an element is drawn. One that only wraps others has no box itself.
  const boxes = (el) => {
    const drawn = (rects) => [...rects].filter((r) => r.width > 0 && r.height > 0);
    const own = drawn(el.getClientRects());
    if (own.length) return own;
    const range = document.createRange();
    range.selectNodeContents(el);
    return drawn(range.getClientRects());
  };

  // readable is how high letters have to be in pixels, and solid from which opacity on
  // something hides what is behind it.
  const readable = 10, solid = 0.5;

  const isLetters = (el) => el instanceof SVGTextContentElement;
  // hides reports whether nothing behind an element can be seen at a point.
  const hides = (el, x, y) => {
    if (isLetters(el)) return false;
    const drawn = paint(el, x, y);
    return drawn ? drawn[3] >= solid : !Number.isNaN(opacity(el)) && opacity(el) >= solid && (el.matches(pictures) || !(el instanceof SVGElement));
  };

  // floats reports whether an element was laid over el on purpose, like a menu.
  const floats = (upper, el) => {
    for (let node = upper; node && !holds(node, el); node = parent(node)) {
      if (node instanceof Element && /absolute|fixed|sticky/.test(getComputedStyle(node).position)) return true;
    }
    return false;
  };

  // reading looks at a line of text where it is drawn. It returns what covers a part of it and
  // how it differs too little from what is behind it.
  const reading = ({ holder, box, turned }) => {
    const y = box.top + box.height / 2;
    const at = (part) => {
      const x = box.left + box.width * part;
      const found = stack(x, y);
      return { x, found, place: found.indexOf(holder) };
    };
    const points = (turned ? [0.5] : [0.1, 0.3, 0.5, 0.7, 0.9]).map(at).filter((p) => p.place >= 0);
    if (!points.length) return {};
    const covers = points.map(({ x, found, place }) => found.slice(0, place).find((el) => !holds(holder, el) && !holds(el, holder) && hides(el, x, y)));
    const covering = covers.filter(Boolean);
    const cover = covering.find((el) => !floats(el, holder));
    const hidden = covering.length === points.length;
    if (cover && (!hidden || cover instanceof SVGElement)) return { cover, hidden };
    if (hidden || holder.closest(':disabled,[aria-disabled="true"]')) return { hidden };

    const s = getComputedStyle(holder), drawing = isLetters(holder);
    const seen = opacity(holder);
    if (Number.isNaN(seen) || s.textShadow !== 'none' || (drawing && s.stroke !== 'none')) return {};
    const css = drawing ? s.fill : s.webkitTextFillColor;
    if (css === 'none' || css.startsWith('url')) return {};
    const letters = [...color(css)];
    letters[3] *= seen * (drawing ? parseFloat(s.fillOpacity) : 1);
    if (letters[3] < 0.05) return {};
    const size = parseFloat(s.fontSize) * transform(holder).scale;
    const needs = size >= 24 || (size >= 18.66 && parseInt(s.fontWeight, 10) >= 700) ? 3 : 4.5;
    let pale;
    points.forEach(({ x, found, place }, i) => {
      if (covers[i]) return;
      const behind = background(found.slice(place), x, y);
      if (!behind) return;
      const front = over(letters, behind), value = contrast(front, behind);
      if (value < needs - 0.05 && !(pale?.value <= value)) pale = { value, needs, colors: [hex(front), hex(behind)] };
    });
    return { pale };
  };

  // background returns the color that elements have together at a point, the topmost first. It
  // is undefined if that can't be told.
  const background = (elements, x, y) => {
    const layers = [];
    for (const el of elements) {
      if (el.localName.includes('-') && !el.shadowRoot && !(el instanceof HTMLUnknownElement) && customElements.get(el.localName)) return undefined;
      if (isLetters(el)) continue;
      const drawn = paint(el, x, y);
      if (!drawn) return undefined;
      layers.push(drawn);
      if (drawn[3] > 0.99) break;
    }
    if (!(layers.at(-1)?.[3] > 0.99)) {
      const scheme = getComputedStyle(document.documentElement).colorScheme;
      if (scheme.includes('dark') && matchMedia('(prefers-color-scheme: dark)').matches) return undefined;
    }
    return layers.reduceRight((below, layer) => over(layer, below), [255, 255, 255]);
  };

  // collisions finds lines of text that are drawn on each other.
  const collisions = (lines) => {
    // The box of a line is higher than its letters, so lines can touch without a collision.
    const drawn = lines.filter((l) => !l.turned && !l.hidden && opacity(l.holder) >= 0.3)
      .map((l) => ({ ...l, top: l.box.top + l.box.height * 0.25, bottom: l.box.bottom - l.box.height * 0.2 }))
      .sort((a, b) => a.top - b.top);
    const found = [];
    drawn.forEach((a, i) => {
      for (const b of drawn.slice(i + 1)) {
        if (b.top >= a.bottom) break;
        const left = Math.max(a.box.left, b.box.left), right = Math.min(a.box.right, b.box.right);
        const down = Math.min(a.bottom, b.bottom) - b.top;
        if (a.node === b.node || right - left < 3 || down < 0.2 * Math.min(a.bottom - a.top, b.bottom - b.top)) continue;
        if (plain(a.node.data) === plain(b.node.data)) continue;
        const x = (left + right) / 2, y = b.top + down / 2;
        const there = stack(x, y), places = [there.indexOf(a.holder), there.indexOf(b.holder)].sort((p, q) => p - q);
        if (places[0] < 0 || there.slice(places[0], places[1]).some((el) => hides(el, x, y))) continue;
        found.push({ kind: 'collision', on: name(a.holder, a.node.data), by: name(b.holder, b.node.data) });
      }
    });
    return found;
  };

  // still waits until an element stops moving, for a second at most.
  const still = async (el) => {
    const end = performance.now() + 1000;
    let last = '';
    while (performance.now() < end) {
      const box = el.getBoundingClientRect();
      const now = [box.x, box.y, box.width, box.height].join();
      if (now === last) return;
      last = now;
      await frame();
    }
  };

  // spot finds a point where a click hits el itself.
  const spot = async (el) => {
    el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
    await still(el);
    const drawn = boxes(el);
    if (!el.isConnected || !drawn.length || getComputedStyle(el).visibility !== 'visible') return { problem: 'hidden' };
    let problem = { problem: 'outside' };
    for (const box of drawn.slice(0, 5)) {
      const left = Math.max(box.left, 0), right = Math.min(box.right, innerWidth);
      const top = Math.max(box.top, 0), bottom = Math.min(box.bottom, innerHeight);
      if (left >= right || top >= bottom) continue;
      const x = (left + right) / 2, y = (top + bottom) / 2;
      const hit = el.getRootNode().elementFromPoint(x, y);
      if (meant(el, hit)) return { x, y };
      if (hit && holds(hit, el)) problem = { problem: 'hidden' };
      else if (hit) problem = { problem: 'covered', by: describe(hit) };
    }
    return problem;
  };

  // guard stops the next click when it would hit something else than el, because the page
  // changed in the last moment. disarm ends that and returns what the click did.
  let meantFor, missed;
  const check = (event) => {
    if (!meantFor || !event.isTrusted) return;
    const hit = event.composedPath()[0];
    // For an element in a closed shadow tree the event only names the host of the tree.
    const inside = () => meantFor.getRootNode().elementFromPoint(event.clientX, event.clientY);
    missed ??= !(meant(meantFor, hit) || (holds(hit, meantFor) && meant(meantFor, inside())));
    if (missed) {
      event.preventDefault();
      event.stopImmediatePropagation();
    }
  };
  // The first listener comes before those of the page, which could keep the click from it.
  const listen = () => {
    for (const kind of ['pointerdown', 'mousedown', 'pointerup', 'mouseup', 'click']) {
      addEventListener(kind, check, { capture: true, passive: false });
    }
  };
  listen();
  const guard = (el) => {
    listen();
    meantFor = el;
    missed = undefined;
  };
  const disarm = () => {
    meantFor = undefined;
    return missed === undefined ? 'none' : missed ? 'missed' : 'hit';
  };

  const chosenByValue = ['date', 'time', 'datetime-local', 'month', 'week', 'color', 'range'];
  const tell = (el) => {
    for (const kind of ['input', 'change']) el.dispatchEvent(new Event(kind, { bubbles: true, composed: true }));
  };

  globalThis.muxon = {
    calm: () => ({ since: performance.now() - changed, changes }),
    title: () => plain(document.title),

    // reveal scrolls to an element, and to the start of one that is larger than the window.
    async reveal(el) {
      const box = el.getBoundingClientRect();
      const to = (size, room) => (size > room ? 'start' : 'center');
      el.scrollIntoView({ block: to(box.height, innerHeight), inline: to(box.width, innerWidth), behavior: 'instant' });
      await still(el);
      return boxes(el).length ? {} : { problem: 'hidden' };
    },

    // hides reports whether the document or an area in it has more than what is visible.
    hides() {
      const page = document.scrollingElement ?? document.documentElement;
      if (page.scrollHeight > innerHeight + 1 || page.scrollWidth > innerWidth + 1) return true;
      const more = (size, room, overflow) => room > 0 && size > room + 1 && /auto|scroll/.test(overflow);
      const search = (root) => [...root.querySelectorAll('*')].some((el) => {
        if (el.shadowRoot && search(el.shadowRoot)) return true;
        if (el === page || (el.scrollHeight <= el.clientHeight + 1 && el.scrollWidth <= el.clientWidth + 1)) return false;
        const style = getComputedStyle(el);
        return more(el.scrollHeight, el.clientHeight, style.overflowY) || more(el.scrollWidth, el.clientWidth, style.overflowX);
      });
      return search(document);
    },

    // below returns how much of the document is under the window.
    below() {
      const page = document.scrollingElement ?? document.documentElement;
      return Math.max(0, page.scrollHeight - innerHeight);
    },

    // layout finds what sticks out of its box, is cut off, is too small to read, or makes the
    // page scroll sideways. It leaves out what a page places or hides there on purpose.
    layout() {
      const slack = 1, found = [], styles = new Map();
      const style = (el) => {
        if (!styles.has(el)) styles.set(el, getComputedStyle(el));
        return styles.get(el);
      };
      const clips = (overflow) => overflow === 'hidden' || overflow === 'clip';
      const add = (kind, el, size, room, by) => found.push({ kind, on: name(el), size: Math.round(size), room: Math.round(room), by: by && name(by) });

      // inside returns where the content of an element belongs: in its box without the border.
      const inside = (el) => {
        const box = el.getBoundingClientRect(), s = style(el);
        const scaleX = box.width / el.offsetWidth || 1, scaleY = box.height / el.offsetHeight || 1;
        return {
          left: box.left + parseFloat(s.borderLeftWidth) * scaleX, right: box.right - parseFloat(s.borderRightWidth) * scaleX,
          top: box.top + parseFloat(s.borderTopWidth) * scaleY, bottom: box.bottom - parseFloat(s.borderBottomWidth) * scaleY,
        };
      };
      const placed = (el) => {
        const s = style(el);
        const moved = s.position === 'relative' && [s.left, s.right, s.top, s.bottom].some((v) => parseFloat(v));
        const pulled = [s.marginLeft, s.marginRight, s.marginTop, s.marginBottom].some((v) => parseFloat(v) < 0);
        return moved || pulled || s.position === 'absolute' || s.position === 'fixed' || s.transform !== 'none' || s.translate !== 'none';
      };
      const hasBox = (s) => parseFloat(s.borderBottomWidth) > 0 || s.boxShadow !== 'none' || !/^(transparent|rgba\(.*, 0\)|.*\/ 0\))$/.test(s.backgroundColor);

      // held reports whether something around el scrolls or clips what sticks out of it.
      const held = (el) => {
        for (let node = parent(el); node; node = parent(node)) {
          if (isPage(node)) return false;
          if (node instanceof Element && style(node).overflowX !== 'visible') return true;
        }
        return false;
      };

      const spills = (el) => {
        const s = style(el);
        const wide = s.overflowX === 'visible' && el.scrollWidth > el.clientWidth + slack;
        const tall = s.overflowY === 'visible' && el.scrollHeight > el.clientHeight + slack && hasBox(s);
        if (!el.clientWidth || !el.clientHeight || !(wide || tall) || !shown(el) || held(el)) return;
        const room = inside(el);
        let across = 0, down = 0, wideBy, tallBy;
        for (const child of el.childNodes) {
          const isElement = child.nodeType === 1;
          if (isElement ? !shown(child) || placed(child) : !isText(child)) continue;
          for (const box of isElement ? [child.getBoundingClientRect()] : textBoxes(child)) {
            if (!box.width || !box.height) continue;
            const x = Math.max(box.right - room.right, room.left - box.left), y = box.bottom - room.bottom;
            if (wide && x > across) [across, wideBy] = [x, isElement ? child : undefined];
            // The box of a text can be taller than its line, which nobody sees.
            if (tall && isElement && style(child).display !== 'inline' && y > down) [down, tallBy] = [y, child];
          }
        }
        if (across > slack) add('wide', el, across, room.right - room.left, wideBy);
        if (down > slack) add('tall', el, down, room.bottom - room.top, tallBy);
      };

      const cuts = (node) => {
        const holder = node.parentElement;
        if (!holder || holder.closest(unseen) || !shown(holder)) return;
        const lines = textBoxes(node);
        let block, position = 'static';
        for (let el = holder; el && lines.length; el = parent(el)) {
          if (isPage(el)) return;
          if (!(el instanceof Element)) continue;
          // Hardly anything clips what stays in its place in the window.
          if (position === 'fixed') return;
          const s = style(el);
          if (!block && s.display !== 'inline' && s.display !== 'contents') block = el;
          // What is taken out of the flow is only clipped by what it is placed in.
          const free = position === 'absolute' && s.position === 'static' && s.transform === 'none';
          if (!free && (s.display !== 'inline' || el instanceof SVGSVGElement)) {
            if (/auto|scroll/.test(s.overflowX + s.overflowY)) return;
            const room = inside(el), width = room.right - room.left, height = room.bottom - room.top;
            const x = clips(s.overflowX), y = clips(s.overflowY);
            if ((x || y) && (width <= 2 || height <= 2)) return;
            for (const line of lines) {
              const across = Math.min(line.right, room.right) - Math.max(line.left, room.left);
              const down = Math.min(line.bottom, room.bottom) - Math.max(line.top, room.top);
              if ((x && across <= 0) || (y && down <= 0)) continue;
              const dots = el === block && s.textOverflow !== 'clip';
              if (x && !dots && across < line.width - slack) return found.push({ kind: 'cut', on: name(holder, node.data), size: Math.round(line.width), room: Math.round(across) });
              if (y && down > line.height * 0.2 && down < line.height * 0.8) return found.push({ kind: 'cut', on: name(holder, node.data), size: Math.round(line.height), room: Math.round(down) });
            }
          }
          if (s.position !== 'static' || !free) position = s.position;
        }
      };

      // small finds text that nobody can read, such as the one of a drawing that was shrunk.
      const small = (node) => {
        const holder = node.parentElement;
        if (!holder || !hasWords(node) || holder.closest(unseen) || holder.closest('sub,sup') || !shown(holder) || !textBoxes(node).length) return;
        const set = parseFloat(style(holder).fontSize), size = set * transform(holder).scale;
        if (set > 0 && size > 0.5 && size < readable - 0.05) found.push({ kind: 'small', on: name(holder, node.data), value: size, needs: set });
      };

      const page = document.scrollingElement ?? document.documentElement;
      const stays = [document.documentElement, document.body].some((el) => el && clips(style(el).overflowX));
      if (page.scrollWidth > innerWidth + slack && !stays) {
        const out = (el) => { const box = el.getBoundingClientRect(); return box.width > 0 && box.right > innerWidth + slack; };
        const by = [...document.body.querySelectorAll('*')].find((el) => shown(el) && out(el) && (isPage(el.parentElement) || !out(el.parentElement)));
        add('sideways', page, page.scrollWidth, innerWidth, by);
      }
      const walk = (root) => {
        const nodes = document.createTreeWalker(root, NodeFilter.SHOW_ELEMENT | NodeFilter.SHOW_TEXT);
        for (let node = nodes.nextNode(); node && found.length < 200; node = nodes.nextNode()) {
          if (isText(node)) {
            cuts(node);
            small(node);
          }
          if (node.nodeType !== 1) continue;
          if (node.shadowRoot) walk(node.shadowRoot);
          if (node instanceof HTMLElement && !isPage(node)) spills(node);
        }
      };
      walk(document);
      return found;
    },

    // legible finds text in the window that something covers, that lies on other text, or that
    // hardly differs from what is behind it. It leaves out what can't be told, such as text on
    // a picture.
    legible() {
      const found = [], texts = [], roots = [document];
      const moving = document.getAnimations().filter((a) => a.playState === 'running').map((a) => a.effect?.target).filter(Boolean);
      const walk = (root) => {
        const nodes = document.createTreeWalker(root, NodeFilter.SHOW_ELEMENT | NodeFilter.SHOW_TEXT);
        for (let node = nodes.nextNode(); node && texts.length < 2000; node = nodes.nextNode()) {
          if (node.shadowRoot) {
            roots.push(node.shadowRoot);
            walk(node.shadowRoot);
          }
          const holder = node.parentElement;
          if (!isText(node) || !holder || holder.closest(unseen) || !shown(holder) || moving.some((el) => holds(el, holder))) continue;
          const { turned } = transform(holder);
          for (const box of textBoxes(node)) {
            if (box.right > 0 && box.bottom > 0 && box.left < innerWidth && box.top < innerHeight) texts.push({ node, holder, box, turned });
          }
        }
      };
      walk(document);

      // What takes no clicks is not found at a point, although it is drawn there.
      const all = new CSSStyleSheet();
      all.replaceSync('* { pointer-events: auto !important }');
      const before = roots.map((root) => [...root.adoptedStyleSheets]);
      roots.forEach((root, i) => { root.adoptedStyleSheets = [...before[i], all]; });
      try {
        const lines = texts.map((text) => ({ ...text, ...reading(text) }));
        for (const line of lines) {
          if (line.cover) found.push({ kind: 'covered', on: name(line.holder, line.node.data), by: name(line.cover) });
          if (line.pale && hasWords(line.node)) found.push({ kind: 'pale', on: name(line.holder, line.node.data), ...line.pale });
        }
        found.push(...collisions(lines));
      } finally {
        roots.forEach((root, i) => { root.adoptedStyleSheets = before[i]; });
      }
      return found;
    },

    async point(el) {
      const first = await spot(el);
      let place = first;
      let on = el;
      for (const label of el.labels ?? []) {
        if (!place.problem) break;
        on = label;
        place = await spot(label);
      }
      if (place.problem) return first;
      guard(el);
      return place;
    },
    landed: disarm,

    // through turns a point in a frame into one in the page around it.
    async through(el, x, y) {
      const at = () => {
        const box = el.getBoundingClientRect();
        const style = getComputedStyle(el);
        const scaleX = box.width / el.offsetWidth || 1, scaleY = box.height / el.offsetHeight || 1;
        return {
          x: box.left + (el.clientLeft + parseFloat(style.paddingLeft) + x) * scaleX,
          y: box.top + (el.clientTop + parseFloat(style.paddingTop) + y) * scaleY,
        };
      };
      let point = at();
      if (point.x < 0 || point.y < 0 || point.x >= innerWidth || point.y >= innerHeight) {
        scrollBy({ left: point.x - innerWidth / 2, top: point.y - innerHeight / 2, behavior: 'instant' });
        await still(el);
        point = at();
      }
      const hit = el.getRootNode().elementFromPoint(point.x, point.y);
      if (!hit) return { problem: 'outside' };
      if (!holds(el, hit)) return { problem: 'covered', by: describe(hit) };
      return point;
    },

    focus(el) {
      el.focus();
      return holds(el, el.getRootNode().activeElement ?? document.body) || el === document.body ? {} : { problem: 'focus' };
    },

    // field gets a field ready for text that replaces what is in it.
    field(el, text) {
      const input = el instanceof HTMLInputElement, area = el instanceof HTMLTextAreaElement;
      if (!input && !area && !el.isContentEditable) return { problem: 'no field' };
      if (el.disabled || el.readOnly) return { problem: el.disabled ? 'disabled' : 'readonly' };
      if (input && ['checkbox', 'radio', 'button', 'submit', 'reset', 'image'].includes(el.type)) return { problem: 'no field' };
      if (input && el.type === 'file') return { problem: 'file' };
      if (input && chosenByValue.includes(el.type)) {
        const before = el.value;
        el.value = text;
        if (el.value !== text) {
          const got = el.value;
          el.value = before;
          return { problem: 'format', kind: el.type, got };
        }
        tell(el);
        return { done: true };
      }
      const focused = this.focus(el);
      if (focused.problem) return focused;
      if (el.select) el.select();
      else getSelection().selectAllChildren(el);
      return { empty: (area || input ? el.value : el.textContent) === '' };
    },

    home: () => ({ origin: globalThis.origin }),

    // enter replaces the text of a field without keys, so that no other frame can get them.
    enter(el, text) {
      const ready = this.field(el, text);
      if (ready.problem || ready.done) return ready;
      return document.execCommand('insertText', false, text) ? {} : { problem: 'not taken' };
    },

    choose(el, text) {
      if (!(el instanceof HTMLSelectElement)) return { problem: 'no list' };
      if (el.disabled) return { problem: 'disabled' };
      const options = [...el.options];
      const wanted = plain(text);
      const labels = options.map((o) => plain(o.label || o.text));
      let found = options.filter((_, i) => labels[i] === wanted);
      if (!found.length) found = options.filter((_, i) => labels[i].toLowerCase() === wanted.toLowerCase());
      if (!found.length) return { problem: 'no option', options: labels.slice(0, 50), count: labels.length };
      const option = found.find((o) => !o.disabled && !o.parentElement.disabled);
      if (!option) return { problem: 'option disabled' };
      el.focus();
      if (option.selected && !el.multiple) return {};
      option.selected = true;
      tell(el);
      return {};
    },

    // trees returns the document and every open shadow tree in it.
    trees() {
      const found = [document];
      for (let i = 0; i < found.length; i++) {
        for (const el of found[i].querySelectorAll('*')) if (el.shadowRoot) found.push(el.shadowRoot);
      }
      return found;
    },

    // pointers finds what shows the hand of a link although nothing else tells that it
    // can be clicked.
    pointers() {
      const known = 'a[href],button,input,select,textarea,label,summary,option,[role],[tabindex],[contenteditable]';
      const hand = (el) => el instanceof Element && getComputedStyle(el).cursor === 'pointer';
      const found = [];
      const walk = (root) => {
        for (const el of root.querySelectorAll('*')) {
          if (el.shadowRoot) walk(el.shadowRoot);
          if (hand(el) && !el.closest(known) && !hand(parent(el))) found.push(el);
        }
      };
      walk(document);
      return found;
    },
  };
})();
