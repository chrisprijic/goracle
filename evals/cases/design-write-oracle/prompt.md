Use the goracle-design skill to write the oracle for `Quota.Spend` in quota.go, in quota_oracle_test.go. go.mod already has goracle.

I approved this law earlier today: "For every sequence of amounts, Spend accepts exactly the positive amounts that fit what remains, and a rejected call leaves the quota unchanged." Authority: the documentation of `Quota.Spend`. Limits: one caller, and ten units.

Write it, run it, and check it for gaps. Then tell me where it stands.
