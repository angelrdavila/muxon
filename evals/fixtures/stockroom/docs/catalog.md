# Catalog

A product has a SKU, a name, a price in cents and a weight in grams. SKUs are upper case; input in lower case means the same product.

A **bundle** is sold under its own SKU and price, but is packed from other products. Its contents say how many of each go into one bundle. Contents can be bundles too. A bundle has no stock and no weight of its own.

The shop may change the contents of a bundle at any time. Orders that were placed before don't change; see [orders](orders.md#what-an-order-keeps).

Changing a price never changes an order either.
