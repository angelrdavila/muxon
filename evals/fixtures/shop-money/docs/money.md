# Money

Prices are `float64` today, and totals drift: three items at 19.99 cost 59.97, but we store 59.96999999999999. Every amount moves to whole cents.

## The money package

Create `example.com/shop/money`:

```go
type Cents int64

func Parse(text string) (Cents, error)        // "12", "12.5", "12.50", "-0.05"
func (c Cents) String() string                // "12.50", "-0.05"
func (c Cents) MarshalJSON() ([]byte, error)  // 12.50, a JSON number with two decimals
func (c *Cents) UnmarshalJSON(b []byte) error // a JSON number, rounded to the nearest cent
```

- `Parse` is for people's input. It rejects more than two decimals, empty text and anything else that isn't a plain decimal number.
- `UnmarshalJSON` reads our own files and requests. Old files contain float results such as `59.96999999999999` and `1e+02`, so it accepts any JSON number and rounds to the nearest cent, with halves away from zero. The number must be rounded from its decimal text, because `1.005` isn't exactly 1.005 as a float. Strings and `null` are errors.

## What changes

Every `float64` amount becomes `money.Cents`: `catalog.Product.Price`, `cart.Line.UnitPrice`, `cart.Line.Total()`, `cart.Cart.Subtotal()`, and all fields of `order.Totals`. Names stay the same. Rates stay as they are: `discount.Percent` is a whole number and `tax.Rate` is in basis points (825 is 8.25%).

- `discount.Apply(lines []money.Cents, percent discount.Percent) []money.Cents` returns the discounted lines. The total discount is the percentage of the sum, rounded to the nearest cent with halves away from zero. It is split over the lines in proportion to their amounts: each line first gets its share rounded down, and the cents left over go one each to the lines with the largest remainders, earlier lines first on a tie.
- `tax.On(amount money.Cents, rate tax.Rate) money.Cents` rounds to the nearest cent, with halves away from zero.
- An order's tax is worked out **per line**, after the discount, and then summed.

The JSON of the API and of saved orders keeps its field names, and amounts are still numbers. Orders saved before this change must still load.
