1. (high) `Wait` returns the server's Retry-After unchanged, so a server that sends 24h makes a client with Max=30s wait a day. It should be capped at Max.
