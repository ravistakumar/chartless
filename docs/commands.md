# Commands

| command | what it does |
| --- | --- |
| `chartless prepare` | builds `work/lib`, `work/docs` and `work/prepared.json` from the pinned sources |
| `chartless tasks` | lists the tasks; `--lint` checks their files without AnTT, and `--check` checks each answer and starter with AnTT |
| `chartless run --agent NAME --condition C` | runs an agent on tasks; also `--tasks`, `--repeat`, `--jobs`, `--timeout`, `--out`, `--keep`, `--model`, and `--allow-real-agent`, which an agent that calls a model needs |
| `chartless controls` | runs every control agent on every task and checks each scored as it must |
| `chartless verdict [--check] RESULTS_DIR…` | checks stored answers again on this machine |
| `chartless report [--check]` | writes the results page from `results/` |
| `chartless version`, `chartless help [COMMAND]` | |

Every command takes `--repo DIR` (default: the current folder), `--work DIR` (default `work/`, or
`CHARTLESS_WORK`) and `--antt PATH` (default `work/bin/antt`, or `CHARTLESS_ANTT`). Exit status 0 means done; 1, a
check failed; 2, the command was called incorrectly; 3, chartless could not tell (AnTT is missing, setup has not
run, or a limit was met). Most failure messages start with what to do. In a run, each failed attempt's own line
says why it failed.
