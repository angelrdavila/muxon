# Architecture

Every change is an event. `App` checks a request, appends one event to the log and publishes it on the bus.

```
App -> service -> log -> bus -> projections (catalog, ledger, reservations, order book)
                             -> listeners   (page cache, outbox)
```

- A **projection** keeps state that can be rebuilt from the log. It sees every event, in order, also when the app starts.
- A **listener** reacts to events that happen now. It sees nothing during a start, so no mail is sent twice.
- The bus calls projections in the order in which they were added, and listeners after all of them.

| Package | What it does | Rules |
|---|---|---|
| `events` | Log, bus, snapshots | [events.md](events.md) |
| `catalog` | Products, bundles, search, CSV import | [catalog.md](catalog.md) |
| `inventory` | On hand, reserved, available, reorder list | [stock.md](stock.md) |
| `orders` | Order book and the order service | [orders.md](orders.md) |
| `shipping` | Pick lists, parcel weight, rates, labels | [orders.md](orders.md) |
| `storefront` | Product pages and their cache | [storefront.md](storefront.md) |
| `notify` | Mails to customers and to the buyer | [orders.md](orders.md) |
| `reports` | Stock and sales tables | [reports.md](reports.md) |
