While a refresh waits for the loader, a save can land.

An ordinary refresh:

    c.Refresh("theme")        // stores "light"
    c.Set("theme", "dark")
    c.Get("theme")            // "dark"

The same two calls, with a slow loader:

    go c.Refresh("theme")     // the loader is still working
    c.Set("theme", "dark")
    c.Get("theme")            // "dark"
    // the loader returns "light"
    c.Get("theme")            // "light"

The user saved dark, saw dark, and is back on light with no error.

Which should it be?

1. The save wins, and the refresh drops its older value (recommended).
2. The refresh wins, as today, and the documentation says so.
