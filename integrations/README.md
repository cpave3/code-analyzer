# Integrations

- [claude-code/](claude-code/README.md): a Claude Code skill
  (`codeeval-complexity`) and Stop hook template that run `codeeval check` and
  guide fixes. `codeeval hook install --tool claude-code` installs the
  hooks; the skill is copied by hand.
- [git/](git/README.md): a `commit-msg` hook template that adds agent
  provenance trailers (`Agent`, `Agent-Harness`, `Agent-<Key>`) from the
  environment, for `codeeval attribution`.
- `legato/`: the [Legato managed hook](../README.md#legato-managed-hook)
  (`HOOK.yaml` and `stop-analyze.sh`), installed with
  `codeeval hook install --tool legato`.
- `legato-plugin/`: the [Legato plugin](../README.md#legato-plugin)
  (`PLUGIN.yaml`, `run.sh`, and `index.html`, built from the dashboard by
  `task web:plugin`), installed with `codeeval plugin install --tool legato`.
