/* Runs first in every HTML file of a preview, and tells the frame page around it what the
   file asked for and did not get. The frame page treats all of it as untrusted. */
(() => {
  const own = document.currentScript;
  const files = new URL('files/', own.src).href;
  own.remove();
  if (top === self) return;

  const isPage = parent === top;
  const tell = (kind, detail) => top.postMessage({ muxon: kind, ...detail }, '*');
  const addressOf = value => {
    if (!value) return '';
    try {
      return new URL(value.baseVal ?? value, document.baseURI).href;
    } catch {
      return '';
    }
  };

  if (isPage) {
    tell('start', { url: location.href });
    addEventListener('DOMContentLoaded', () => tell('title', { text: document.title }));
    addEventListener('message', event => {
      if (event.source !== top || typeof event.data?.muxon !== 'string') return;
      event.stopImmediatePropagation();
      const { muxon, x, y } = event.data;
      if (muxon === 'reload') {
        tell('leave', { x: scrollX, y: scrollY });
        location.reload();
      } else if (muxon === 'scroll') {
        const scroll = () => scrollTo({ left: x, top: y, behavior: 'instant' });
        scroll();
        addEventListener('DOMContentLoaded', scroll);
        addEventListener('load', scroll);
      }
    });
  }

  document.addEventListener('securitypolicyviolation', event => {
    if (event.disposition === 'enforce') tell('blocked', { url: event.blockedURI, rule: event.effectiveDirective });
  });

  for (const [holder, name] of [[window, 'localStorage'], [window, 'sessionStorage'], [window, 'indexedDB'],
    [window, 'caches'], [Document.prototype, 'cookie']]) {
    const found = Object.getOwnPropertyDescriptor(holder, name);
    if (!found?.get || !found.configurable) continue;
    const telling = use => function (...value) {
      tell('refused', { text: name });
      return use.apply(this, value);
    };
    Object.defineProperty(holder, name, { ...found, get: telling(found.get), set: found.set && telling(found.set) });
  }

  /* No policy of a browser keeps these from other sites. */
  for (const name of ['RTCPeerConnection', 'webkitRTCPeerConnection']) {
    if (name in window) Object.defineProperty(window, name, { get: () => tell('refused', { text: name }) });
  }

  addEventListener('error', event => {
    if (!(event.target instanceof Element)) return;
    const { currentSrc, src, href, data } = event.target;
    const url = addressOf(currentSrc || src || href || data);
    if (url.startsWith(files)) tell('failed', { text: url.slice(files.length) });
  }, true);
  const fonts = () => {
    for (const font of document.fonts) if (font.status === 'error') tell('failed', { text: `the font ${font.family}` });
  };
  document.fonts.addEventListener('loadingdone', fonts);
  document.fonts.ready.then(fonts);

  addEventListener('click', event => {
    if (event.defaultPrevented) return;
    const link = event.composedPath().find(node => node.href && /^(a|area)$/i.test(node.localName));
    const url = link && addressOf(link.href);
    if (!url || url.startsWith('javascript:')) return;
    if (!url.startsWith(files)) {
      event.preventDefault();
      tell('blocked', { url });
    } else if (/^_(blank|top|parent)$/i.test(link.getAttribute('target'))) {
      event.preventDefault();
      location.href = url;
    }
  });
  addEventListener('submit', event => {
    const method = event.submitter?.getAttribute('formmethod') ?? event.target.getAttribute('method');
    if (event.defaultPrevented || !/^post$/i.test(method)) return;
    event.preventDefault();
    tell('refused', { text: 'sending a form' });
  });
})();
