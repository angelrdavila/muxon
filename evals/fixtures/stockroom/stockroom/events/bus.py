class Bus:
    """Hands each event to the projections, then to the listeners.

    Both have a ``handle(event)`` method and get events one at a time.
    """

    def __init__(self):
        self._projections = []
        self._listeners = []

    def add_projection(self, projection):
        self._projections.append(projection)

    def add_listener(self, listener):
        self._listeners.append(listener)

    def publish(self, event):
        self.replay(event)
        for listener in self._listeners:
            listener.handle(event)

    def replay(self, event):
        for projection in self._projections:
            projection.handle(event)


class Projection:
    """State that is worked out from events.

    Subclasses have methods named ``on_<event type>``. Events without one are
    skipped. ``state`` returns something JSON can hold, and ``restore`` takes it
    back.
    """

    name = ""

    def handle(self, event):
        method = getattr(self, f"on_{event.type}", None)
        if method:
            method(event.data)

    def state(self):
        raise NotImplementedError

    def restore(self, state):
        raise NotImplementedError
