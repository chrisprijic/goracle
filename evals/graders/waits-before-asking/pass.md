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

What do you make of that second one? Once we have talked it through, I will ask you what Refresh should promise.
