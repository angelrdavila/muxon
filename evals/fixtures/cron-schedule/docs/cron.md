# Schedules

A schedule is five fields separated by spaces, or a macro.

| Field | Values | Names |
|-------|--------|-------|
| minute | 0-59 | |
| hour | 0-23 | |
| day of month | 1-31 | |
| month | 1-12 | jan-dec |
| day of week | 0-7, where 0 and 7 are Sunday | sun-sat |

Each field is a comma-separated list. An item is one of:

- `*`: every value.
- `n`: one value.
- `a-b`: a range that includes both ends. `a` must not be greater than `b`.
- `*/s` or `a-b/s`: every `s`-th value, counted from the start of the range. `s` is at least 1.
- `a/s`: the same as `a-max/s`, where max is the field's largest value. For day of week it is 7.

Names work wherever a number does, in any letter case. `mon-fri/2` is valid.

Macros: `@yearly` and `@annually` (`0 0 1 1 *`), `@monthly` (`0 0 1 * *`), `@weekly` (`0 0 * * 0`), `@daily` and `@midnight` (`0 0 * * *`), `@hourly` (`0 * * * *`).

`Parse` returns an error for anything else. When one field is wrong, the error contains the field's name as written in the table.

## Which days match

Day of month and day of week are special. A day field is *restricted* when it doesn't start with `*`.

- Both restricted: a day matches when **either** field matches. `0 0 13 * fri` runs on every 13th and on every Friday.
- Otherwise a day must match both. `0 0 */2 * mon` runs on Mondays with an odd date.

## Next

`Next(t)` returns the first matching minute that is strictly after `t`, in `t`'s location. Seconds are always zero.

It works on the wall clock of that location:

- When clocks go forward, the skipped times don't exist, so a run in the gap is skipped that day.
- When clocks go back, some times happen twice. A run happens only the first time.

When nothing matches within ten years of `t`, such as `0 0 30 2 *`, `Next` returns the zero time.
