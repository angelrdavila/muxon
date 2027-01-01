class PageCache:
    """Keeps finished pages until the next event."""

    def __init__(self, limit=500):
        self._limit = limit
        self._pages = {}
        self.hits = 0

    def handle(self, event):
        self._pages.clear()

    def get(self, key, build):
        if key in self._pages:
            self.hits += 1
            return dict(self._pages[key])
        page = build()
        if len(self._pages) >= self._limit:
            self._pages.pop(next(iter(self._pages)))
        self._pages[key] = page
        return dict(page)
