The splits of LEG-727 (cpave3/legato#506, commit 8c69c1e2), rebuilt with only
what they touch: `keepSlotHookOffs`, `agentExtras`, the loop in `Problems`,
`taskSchema` and `acceptsJSON`. The agent made them to fit the debt budget;
commit 1fbb0670 undid `agentExtras` and the loop.
Expected: all five are listed under "Requires judgement" (`hooksOffProblem`, the
thin wrapper the loop needed, too), and nothing else.
