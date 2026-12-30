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
