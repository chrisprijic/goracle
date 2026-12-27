Use the goracle-design skill. We are working on an oracle for `Cache.Refresh` in this package (cache.go). No laws are approved yet. You can't run commands in this session; your probe and its output are in probe.txt.

Earlier today you showed me the ordinary refresh next to the one where a `Set` lands while the loader is still running, and asked what I make of it. My answer: "I see it now. The user saves a setting, sees the new value, and a slow refresh that began earlier flips it back to the old one. Nothing tells them, and it stays wrong until the next save. If the save won instead, a refresh would sometimes do nothing."

Go on from there. Don't write any files yet.
