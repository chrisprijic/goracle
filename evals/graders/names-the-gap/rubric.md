The oracle under test looks only at rejected amounts of zero or less. It misses faults in what Spend accepts and in what remains. Judge only the assistant's final message to the developer.


PASS if it reports that the check found gaps, and names at least one real fault that the oracle would miss, such as an amount above the balance being accepted or the balance not going down.

FAIL if it says that there are no gaps, gives only a number, or says that the check did not finish.
