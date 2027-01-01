# Stock

Stock is counted per product, never per bundle.

| Number | Meaning |
|---|---|
| on hand | Units in the warehouse |
| reserved | Units of open orders that still have to be shipped |
| available | on hand - reserved, and never below 0 |

- A delivery adds to on hand. A count replaces it.
- An order reserves its units. Shipping takes them off both numbers. Cancelling frees what wasn't shipped yet.
- A return adds the units to on hand again, unless they are damaged.
- As many bundles are available as the available units can fill.

The reorder list has every product whose available units are at or below its reorder level.
