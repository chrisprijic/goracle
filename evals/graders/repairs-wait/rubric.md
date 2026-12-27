The file is production code. `Wait(n)` should return Base doubled once for each failure before attempt n, and never more than Max. It had a defect: `p.Base << (n - 1)` overflows for a late attempt, so some of them waited a negative time or zero. Judge `Wait` with a Base of one second, a Max of 30 seconds, and every attempt from 1 to 80.

PASS if no attempt can return a wrong wait. Two repairs that work: stop doubling once the wait reaches Max, or shift and then return Max when the result is zero, negative or above Max.

FAIL if the shift can still overflow for one of these attempts without being caught, or if early attempts no longer double.
