# stockroom

Orders and stock for a small shop: catalog, order book, stock ledger, product pages, shipping and reports. Python 3, standard library only.

```sh
python -m stockroom <folder> page KET-CU     # what a visitor sees
python -m stockroom <folder> stock           # stock report
python -m stockroom <folder> sales           # units sold per item
python -m stockroom <folder> order 1004      # one order
python -m unittest                           # tests
```

`<folder>` holds the event log of one shop. The warehouse scripts call the methods of `App` in [`stockroom/app.py`](stockroom/app.py), so their names, arguments and results can't change.

The rules of the shop are in [`docs/`](docs/architecture.md).
