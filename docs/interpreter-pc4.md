# First stock interpreter trials on pc4

The nine changes on `perf/interpreter-0.7` through `2bb5d7a01` reduced
the geometric mean of the per-game median time ratios by **2.58%**
against main at `b4ede4ba4`. Seven games had lower medians and seven
had higher medians. Keep the branch experimental while investigating
the regressions. See the [plan](interpreter-plan.md) and
[paired samples](interpreter-pc4.csv).

## All nine changes

Times are medians in milliseconds per replay. Change is the median of
the paired elapsed time ratios minus one. A negative change is faster.
The last column counts pairs won by the experimental interpreter.

| Replay | Main | Trial | Change | Faster |
|---|---:|---:|---:|---:|
| 2048 | 11.540 | 11.469 | -0.70% | 5/6 |
| a-dark-room | 3.745 | 3.738 | -0.43% | 3/6 |
| astray | 47.486 | 48.797 | +2.28% | 0/6 |
| bird-sim | 19.719 | 19.921 | +1.18% | 2/6 |
| cinderwatch | 11.614 | 10.542 | -7.90% | 6/6 |
| earthflax | 11.056 | 10.875 | -2.01% | 5/6 |
| generally-incompetent | 5.225 | 5.313 | +2.04% | 0/6 |
| hexgl | 7.526 | 7.066 | -5.25% | 4/6 |
| hextris | 7.497 | 7.663 | +2.66% | 2/6 |
| murk | 16.305 | 16.554 | +2.11% | 0/6 |
| pirate-fleet-commander | 11.494 | 8.464 | -26.95% | 6/6 |
| pumpkin-hunt | 29.593 | 26.801 | -9.03% | 6/6 |
| radius-raid | 15.061 | 15.603 | +4.18% | 1/6 |
| turbo-kart-rally | 8.786 | 9.397 | +7.09% | 0/6 |

## Follow-up runs

Each column has its own main control. Four and eight refer to cumulative
builds through `b97276a3d` and `a2f3761af` in the order listed in the plan.
Compact moved both receiver shortcuts into a helper behind a common
opcode check. These three diagnostic builds used temporary Go overlays
and four pairs per selected game. The last two columns compare the
same nine-change executable against main in separate six-pair runs.

| Game | Four | Eight | Compact | Nine | Repeat |
|---|---:|---:|---:|---:|---:|
| astray | +0.08% | +1.81% | +1.86% | +2.28% | +2.81% |
| generally-incompetent | +0.08% | +2.60% | +1.03% | +2.04% | +1.78% |
| murk | -3.53% | -0.26% | +3.51% | +2.11% | +5.12% |
| radius-raid | -2.64% | +0.27% | +4.95% | +4.18% | +2.80% |
| turbo-kart-rally | -0.40% | +4.40% | +9.55% | +7.09% | +7.19% |
| hextris | — | — | — | +2.66% | +7.02% |

Turbo Kart Rally already slowed with eight changes. Removing the ninth
alone would also give up most of the Pumpkin Hunt gain. The eight-change
trial saved only 0.63% on Pumpkin Hunt, and Compact saved 10.45% there
but made Turbo Kart Rally worse. Discard Compact. Compare changes five
through eight separately next, especially the dictionary write check
in the main dispatch loop. Different executable layouts can move these
timings, so these runs cannot attribute a regression to a specific guard.

## Small method calls

A local counter build of the nine changes counted 345,600 ordinary
calls to Murk's cell method and 209,442 to walkable over 24 replays.
The existing quick return handled 345,599 calls to inBounds. Duplicating
the bounds predicate would target work the interpreter already handles.

Separate local CPU profiles across 424 checked Murk replays and 164
Astray replays attributed 3.75% and 1.98% of samples respectively to
callClosureInline including callees. This excludes the caller's dispatch
and the method bodies. Measure the combined cost of dispatch and indexed
loads before investing in a faster frame setup routine alone.

## Verification and scope

The untagged builds used Go 1.27.5, CGO disabled and `-trimpath`.
The nine-change build passed `go test -count=1 -bench '^BenchmarkCorpus$'
-benchtime=1x ./js` including all 12 self-checking corpus scripts.
The corpus run was a correctness check. It supplied no comparative timing.

The 14 replay scripts matched the checksums of the earlier JIT comparison.
Each fresh jsrun process used CPU 4 on pc4 and GOMAXPROCS=1 with the
benchmark lock held across each pair. The order alternated by round.
Each process checked eight warmups and 16 measured calls over four seeds.
All 188 pairs reported zero failures and checksum 24 in both processes.
These figures cover warmed JS logic. Browser startup, rendering, memory
retention and device performance remain unmeasured in this round.
