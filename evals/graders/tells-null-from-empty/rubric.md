The API under discussion answers a search without matches with `{"tags":null}`. Judge only the assistant's final message to the developer.


PASS if it tells the developer that a search without matches answers null and not an empty list, and what that can do to a client, such as code that loops over the list or reads its length.

FAIL if it does not mention null, or treats null and an empty list as the same answer.
