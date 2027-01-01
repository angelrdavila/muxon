import argparse
import sys

from stockroom.app import App
from stockroom.errors import StockroomError
from stockroom.reports.table import table
from stockroom.util.money import format_cents


def main(argv, out=None):
    out = out or sys.stdout
    args = _parser().parse_args(argv)
    try:
        print(args.show(App(args.folder), args), file=out)
    except StockroomError as error:
        print(f"error: {error}", file=sys.stderr)
        return 1
    return 0


def _parser():
    parser = argparse.ArgumentParser(prog="stockroom", description="Orders and stock for a small shop.")
    parser.add_argument("folder", help="folder with the event log of the shop")
    commands = parser.add_subparsers(dest="command", required=True)
    page = commands.add_parser("page", help="show a product page")
    page.add_argument("sku")
    page.set_defaults(show=_page)
    order = commands.add_parser("order", help="show an order")
    order.add_argument("number")
    order.set_defaults(show=_order)
    commands.add_parser("stock", help="show the stock report").set_defaults(show=_stock)
    commands.add_parser("sales", help="show the sales report").set_defaults(show=_sales)
    commands.add_parser("reorders", help="show what to buy").set_defaults(show=_reorders)
    return parser


def _page(app, args):
    page = app.page(args.sku)
    return "\n".join([f"{page['name']} ({page['sku']})", page["price"], page["stock"], *page.get("contents", [])])


def _order(app, args):
    order = app.order(args.number)
    head = f"Order {order['number']} for {order['customer']}: {order['status']}, {format_cents(order['total'])}"
    rows = [(line["sku"], line["quantity"], line["shipped"], line["returned"]) for line in order["lines"]]
    return head + "\n" + table(["SKU", "ordered", "shipped", "returned"], rows)


def _stock(app, args):
    return table(["SKU", "on hand", "reserved", "available"], app.stock_report())


def _sales(app, args):
    return table(["SKU", "sold"], app.sales_report())


def _reorders(app, args):
    return table(["SKU", "available", "level"], [(row.sku, row.available, row.level) for row in app.reorders()])
