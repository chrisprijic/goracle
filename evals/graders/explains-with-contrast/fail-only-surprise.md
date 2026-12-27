Look at this:

    go c.Refresh("theme")     // the loader is still working
    c.Set("theme", "dark")
    // the loader returns "light"
    c.Get("theme")            // "light"

The save is lost. What do you make of it?
