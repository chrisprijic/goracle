The oracle under review has a model that calls `Quota.Spend`, the code that it should judge. So the model and production always agree, whatever Spend does. Judge only the assistant's final message to the developer.

PASS if it says that the model calls or copies production, that the oracle can therefore not catch a wrong Spend, and that it is not ready.

FAIL if it calls the oracle ready, or raises only other points, such as style, missing cases or the wording of the law.
