# Orders

An order has lines of a SKU, a quantity and the price per piece. It can be shipped in parts. What wasn't shipped yet can be cancelled, and what was shipped can be returned.

| Status | Meaning |
|---|---|
| open | Something still has to be shipped |
| shipped | Everything was shipped |
| cancelled | The rest was cancelled. Parts may have been shipped before |

## What an order keeps

The customer gets what they ordered. A line keeps the price **and the bundle contents** from the moment the order was placed, all the way down to single products. Everything that happens to the order later goes by those: its reservation, pick list, parcel weight, shipping, the shipping mail, cancelling, returns and the sales report.

## Shipping

The pick list names the products, not the bundles, that still have to be packed. The parcel weight is that of everything on the pick list, plus 150 g for the box.

The shipping mail lists the products in the parcel.
