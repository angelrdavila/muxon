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

  // boxes returns where an element is drawn. One that only wraps others has no box itself.
  const boxes = (el) => {
    const drawn = (rects) => [...rects].filter((r) => r.width > 0 && r.height > 0);
    const own = drawn(el.getClientRects());
    if (own.length) return own;
    const range = document.createRange();
    range.selectNodeContents(el);
    return drawn(range.getClientRects());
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

    // layout finds what sticks out of its box, is cut off, or makes the page scroll
    // sideways. It leaves out what a page places or hides there on purpose.
    layout() {
      const slack = 1, found = [], styles = new Map();
      const style = (el) => {
        if (!styles.has(el)) styles.set(el, getComputedStyle(el));
        return styles.get(el);
      };
      const name = (el) => ({
        tag: el.localName, id: el.id || '', classes: [...el.classList].join(' '), text: plain(el.innerText ?? el.textContent).slice(0, 60),
      });
      const shown = (el) => el.checkVisibility({ visibilityProperty: true, opacityProperty: true });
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
      const textBoxes = (node) => {
        const range = document.createRange();
        range.selectNodeContents(node);
        return [...range.getClientRects()].filter((r) => r.width > 0 && r.height > 0);
      };
      const isText = (node) => node.nodeType === 3 && plain(node.data) !== '';
      const hasBox = (s) => parseFloat(s.borderBottomWidth) > 0 || s.boxShadow !== 'none' || !/^(transparent|rgba\(.*, 0\)|.*\/ 0\))$/.test(s.backgroundColor);
      const isPage = (el) => el === document.documentElement || el === document.body;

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
        if (!holder || holder.closest('script,style,noscript,template,textarea,select,title,svg') || !shown(holder)) return;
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
          if (!free && s.display !== 'inline') {
            if (/auto|scroll/.test(s.overflowX + s.overflowY)) return;
            const room = inside(el), width = room.right - room.left, height = room.bottom - room.top;
            const x = clips(s.overflowX), y = clips(s.overflowY);
            if ((x || y) && (width <= 2 || height <= 2)) return;
            for (const line of lines) {
              const across = Math.min(line.right, room.right) - Math.max(line.left, room.left);
              const down = Math.min(line.bottom, room.bottom) - Math.max(line.top, room.top);
              if ((x && across <= 0) || (y && down <= 0)) continue;
              const dots = el === block && s.textOverflow !== 'clip';
              if (x && !dots && across < line.width - slack) return found.push({ kind: 'cut', on: { ...name(holder), text: plain(node.data).slice(0, 60) }, size: Math.round(line.width), room: Math.round(across) });
              if (y && down > line.height * 0.2 && down < line.height * 0.8) return found.push({ kind: 'cut', on: { ...name(holder), text: plain(node.data).slice(0, 60) }, size: Math.round(line.height), room: Math.round(down) });
            }
          }
          if (s.position !== 'static' || !free) position = s.position;
        }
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
          if (isText(node)) cuts(node);
          if (node.nodeType !== 1) continue;
          if (node.shadowRoot) walk(node.shadowRoot);
          if (node instanceof HTMLElement && !isPage(node)) spills(node);
        }
      };
      walk(document);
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
