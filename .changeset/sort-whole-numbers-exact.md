---
type: patch
---

The `sort` filter and a collection's `sortBy` now compare every number by its exact value, however large: integers, floats and strings of digits only, in any mix. Before, they compared as floating-point numbers, so whole numbers above 2^53 (9007199254740992) could compare as equal and keep their input order, and an integer and a float near 2^53 could come out in the wrong order. `-.inf` now sorts before every other number and `.inf` after them, and `.nan` after every other number, before text.

An unquoted front matter integer past 18446744073709551615 (2^64 − 1) and below the largest float (about 1.8 × 10^308) is read as a float and keeps only about 16 significant digits, so `18446744073709551616` and `18446744073709551617` sort as equal. Quote such a number (`"18446744073709551617"`) to sort by every digit.

With two pages in a `g` collection, in this path order, `collections.g | sort: "weight"` gives:

| `weight` values | Before | Now |
|---|---|---|
| `9007199254740993`, `9007199254740992` | `9007199254740993 9007199254740992` | `9007199254740992 9007199254740993` |
| `"100000000000000000000"`, `"99999999999999999999"` | `100000000000000000000 99999999999999999999` | `99999999999999999999 100000000000000000000` |
| `9007199254740993`, `"9007199254740992"` | `9007199254740993 9007199254740992` | `9007199254740992 9007199254740993` |
| `9007199254740993`, `9007199254740992.0` | `9007199254740993 9007199254740992` | `9007199254740992 9007199254740993` |
| `10000000000000000000`, `9999999999999999999` | `10000000000000000000 9999999999999999999` | `9999999999999999999 10000000000000000000` |
| `.nan`, `1` | `NaN 1` | `1 NaN` |

With five pages weighted `.inf`, `-.inf`, `.nan`, `1` and `"a"`, the filter gave `-Infinity Infinity NaN 1 a` and now gives `-Infinity 1 Infinity NaN a`.

A collection with `sortBy: "weight"` and `order: "asc"` gives the same order. The default, `order: "desc"`, gives the reverse.
