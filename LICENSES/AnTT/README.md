# AnTT's license and notices

chartless adapts material from AnTT, Copyright 2026 Anthropic PBC, under the Apache License 2.0. This folder
keeps AnTT's license and notice files, copied byte for byte from <https://github.com/anthropics/rattle> at
commit `3237c1496bb7566637d2bacf51c67d8c984d4e56`.

| file here | upstream path | sha256 |
| --- | --- | --- |
| `LICENSE` | `LICENSE` (the same bytes as `antt/LICENSE`) | `a60eea817514531668d7e00765731449fe14d059d3249e0bc93b36de45f759f2` |
| `NOTICE` | `NOTICE` | `e6699580b60364a323427dfd10c4d63876ae3bf20819d0369d8484189d345cb9` |
| `antt/NOTICE.md` | `antt/NOTICE.md`: the third-party notices of AnTT's folder | `d7a021e63d2d51abc94e7d5afad71bb7f4ee09351abb684a47b2f35fadf0008c` |

Do not edit them. They are upstream's own text, and the names in them are upstream's.

## What in chartless is adapted from AnTT

- `tasks/*/` with `"origin": "library"` in `task.json`: the statement of a lemma from AnTT's native library
  (`antt/lib/native/src/`), and a known answer that is often the library's own proof, adapted. Each `.antt` file
  keeps upstream's copyright and license lines and adds a `Changed by chartless:` line that says what changed and
  which file it came from.
- `conditions/improved/SKILL.md`: adapted from AnTT's skill, `skills/antt/SKILL.md`. Its license lines are in an
  HTML comment after its front matter.

Nothing is copied from an upstream `third_party/` folder, nor from a file that is a link into one.

AnTT's library, its primer and documents, and its skill are not in this repository. `make setup` fetches them at
the commit above and checks every file it uses against `upstream.sha256`.

[docs/licensing.md](../../docs/licensing.md) says more.
