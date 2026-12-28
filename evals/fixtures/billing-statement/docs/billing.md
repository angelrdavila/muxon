# Billing

Payment gateways send CSV exports. We import them into a store and build one statement per customer and month.

```
CSV export -> importer -> store -> statement
```

## Events

An export has the columns `source,event_id,customer,invoice,kind,amount,at`. `kind` is `charge` or `refund`. `amount` is a positive decimal and `at` is an RFC 3339 time.

Each gateway numbers its own events, so an event is identified by **source and event id together**. Nothing else about an event is unique: a customer can get two refunds for the same amount on the same invoice in the same second.

Exports overlap. The same event often arrives again in a later file, and importing it again must change nothing. That also holds after the store was saved and loaded.

## Statements

- A statement covers one calendar month **in the customer's own time zone**, given as a UTC offset in minutes.
- `Opening` is the balance of everything before the month. `Closing` is `Opening + Charges - Refunds`, so it equals the next month's `Opening`.
- Lines are in time order. Events at the same time are ordered by source, then event id, both compared as text.
- `Refunds` is a positive number.
