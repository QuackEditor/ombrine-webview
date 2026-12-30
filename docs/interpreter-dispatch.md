# Stock interpreter follow-up on pc4

The combined build reduces the geometric mean of per-game elapsed
ratios by **5.57% against main** and **3.30% against the nine imports**.
It improves 11 of 14 medians against main and 13 against the imports.
In these same rounds the nine imports alone saved 2.15% against main.

The [VM](../js/vm.go) now recognizes numeric subtraction followed by
raising the result to a literal two. Turbo Kart Rally executes that
sequence twice for every candidate track point. Instead of dispatching
two more instructions, the VM squares the difference in place. The
ordinary path handles coercions, BigInt, other exponents and debugging.
The [slot append routine](../js/object.go) handles spare capacity
separately from allocating a larger backing array. It retains the
existing cleanup when an object outgrows its inline storage.

## Six rounds per game

Main is `b4ede4ba4`, Nine is `2bb5d7a01`, and Combined includes both
changes above. Times are milliseconds. Wins count rounds where Combined
beat Nine. Treat differences near zero cautiously.

| Game | Main | Nine | Combined | vs Main | vs Nine | Wins |
|---|---:|---:|---:|---:|---:|---:|
| 2048 | 11.545 | 11.477 | 11.387 | -1.49% | -0.85% | 6/6 |
| a-dark-room | 3.698 | 3.737 | 3.608 | -2.59% | -3.68% | 6/6 |
| astray | 47.871 | 48.636 | 47.412 | +0.08% | -2.41% | 6/6 |
| bird-sim | 19.841 | 19.923 | 19.148 | -3.08% | -3.61% | 6/6 |
| cinderwatch | 11.607 | 10.577 | 10.177 | -11.99% | -3.87% | 6/6 |
| earthflax | 11.135 | 10.863 | 10.209 | -8.52% | -6.04% | 6/6 |
| generally-incompetent | 5.216 | 5.324 | 5.192 | +0.05% | -1.68% | 5/6 |
| hexgl | 7.194 | 7.086 | 6.885 | -4.37% | -2.30% | 6/6 |
| hextris | 7.310 | 7.668 | 7.245 | -1.85% | -5.63% | 5/6 |
| murk | 15.930 | 16.712 | 16.127 | +1.14% | -3.34% | 6/6 |
| pirate-fleet-commander | 11.484 | 8.751 | 8.303 | -27.59% | -3.68% | 6/6 |
| pumpkin-hunt | 29.294 | 26.726 | 26.985 | -8.42% | +1.49% | 2/6 |
| radius-raid | 15.449 | 15.547 | 15.378 | -0.61% | -0.54% | 3/6 |
| turbo-kart-rally | 8.840 | 9.446 | 8.458 | -4.50% | -9.62% | 6/6 |

## Confirmation

A temporary runtime switch in a single executable isolated the arithmetic
shortcut while holding slot growth fixed. Turbo Kart Rally took **8.47%
less time** with it enabled and won all ten pairs. The switch is absent
from the branch. The build comparison alone cannot establish how much
of the remaining improvement comes from changing object storage.

The suite used a source overlay matching `a26bb7153` and `3c1202133`.
The direct worktree build differed in build metadata and had identical
disassembly for the interpreter dispatch function. Six additional pairs
per game against main with this direct build gave the following results.

| Game | Change | Faster |
|---|---:|---:|
| Murk | −1.07% | 4/6 |
| Pumpkin Hunt | −9.75% | 6/6 |
| Turbo Kart Rally | −10.03% | 6/6 |
| Astray | −0.45% | 5/6 |

Murk and Astray changed direction between runs. Treat both as unresolved.
Pumpkin Hunt remains ahead of main but gave up some of the earlier
improvement against Nine. The next profile should focus on the remaining
cost of Murk's indexed tile loads and method calls.

All 814 processes passed the replay checks. The direct build also passed
the full JS package tests including the new squared-difference checks and
one iteration of each of the 12 self-checking benchmark scripts.

## What caused the first regressions?

I added each of the next four changes separately to the first four
imports at `b97276a3d`. Each row shows five rounds, rotating the order of
all five binaries. Negative values mean less elapsed time relative to
the first four imports.

| Game | Dictionary writes | Negative integer strings | Map/Set reuse | Object slots |
|---|---:|---:|---:|---:|
| turbo-kart-rally | -1.03% | -0.15% | -0.63% | +4.79% |
| murk | +0.09% | -0.88% | +0.95% | +3.04% |
| generally-incompetent | +1.61% | +1.66% | -0.39% | +1.86% |
| radius-raid | +4.37% | +4.10% | +0.62% | +2.97% |
| cinderwatch | -8.40% | -0.00% | -2.30% | +3.30% |
| pirate-fleet-commander | +0.65% | -14.27% | -10.51% | +3.04% |

The allocation change looked expensive in this screen. Switching only
the width for three-field objects between four and three slots inside
one executable gave much smaller differences. Turbo Kart Rally actually
improved in five of six pairs. The object patch also changes how appends
handle abandoned storage. Removing the entire patch would lose that
cleanup. Retain the three-slot layout and investigate growth separately.

## Other trials

Width compares three slots against four within one binary over six pairs.
The remaining columns are separate builds against main over four pairs
each. All start with nine imports except Omit slots, which leaves out the
entire eighth change. The dashes mark games outside that trial.

| Game | Width | Group stores | Omit slots | Difference | Literal | Combined |
|---|---:|---:|---:|---:|---:|---:|
| turbo-kart-rally | -1.27% | +3.58% | +3.69% | -3.83% | -0.17% | -10.92% |
| murk | +0.34% | +3.79% | -0.56% | +4.95% | +3.81% | +2.97% |
| radius-raid | +0.09% | +7.72% | +1.28% | +0.76% | -0.51% | -3.10% |
| generally-incompetent | -0.48% | +2.15% | -0.58% | +2.26% | +2.04% | +0.85% |
| cinderwatch | — | -5.58% | -11.48% | -6.59% | -6.43% | -11.24% |
| pumpkin-hunt | +0.77% | -8.19% | -12.11% | -8.40% | -10.22% | -7.55% |
| astray | +0.97% | — | -1.89% | +1.55% | +2.67% | +2.06% |

- Group stores shared the stack cleanup across cached property writes.
  It slowed Radius Raid and Murk.
- Difference combined subtraction and a literal square for numeric
  operands. Literal checked for squares when pushing any integer constant.
  The narrower check performed better on Turbo Kart Rally.
- Combined paired Difference with the change to slot growth. The common
  path appends directly when capacity remains. Only growth needs the old
  slice to clear references after copying. These comparisons cannot
  separate changes to instruction layout from the cost of growth itself.

## Reproduction notes

The builds used Go 1.27.5, CGO disabled, no tags and `-trimpath`.
Temporary source overlays kept experiments out of the working tree.
The [samples](interpreter-dispatch.csv) record milliseconds per replay.
As in the [first comparison](interpreter-pc4.md), each process on pc4
used CPU 4 and GOMAXPROCS=1. The benchmark lock covered each full group
of engines. Each process checked eight warmups and 16 measured calls over
four seeds. Paired trials alternated order. The suite used all six
permutations of three binaries. Reported changes are median within-round
elapsed ratios minus one. Time columns use separate medians.

These results apply to the measured game logic on pc4. Verify startup,
memory use and application-level latency before assuming the same benefit
in the browser or on other CPUs.
