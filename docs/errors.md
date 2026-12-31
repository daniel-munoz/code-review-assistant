# Error codes

When CRA can't do what you asked, it says what went wrong and how to fix it, and exits with code 3:

```
Error: unknown flag --formt (did you mean --format?) [CRA-E101]
  Fix: run code-review-assistant analyze --help to see every flag
  More: https://github.com/daniel-munoz/code-review-assistant/blob/main/docs/errors.md#cra-e101
```

The code in brackets stays the same between versions, so use it to search or in scripts. The wording can change. The original error from the system, git or a library is in the log, if you add `--log-file cra.log`.

Issues that `--fail-on` finds are not errors of this kind. They have no code, and exit with 1 or 2.

- `CRA-E1xx`: [the command line](#the-command-line)
- `CRA-E2xx`: [the configuration](#the-configuration)
- `CRA-E3xx`: [the project](#the-project)
- `CRA-E4xx`: [git](#git)
- `CRA-E5xx`: [files and tools](#files-and-tools)
- `CRA-E900`: [everything else](#everything-else)

## The command line

### CRA-E101

There is no command or flag with this name.

**Fix:** Use the suggested name, if there is one. `code-review-assistant --help` lists the commands, and `code-review-assistant analyze --help` lists the flags of one.

### CRA-E102

A flag has no value, or one that it doesn't take, such as `--format=jsn` or `--churn-days=-1`.

**Fix:** Use a value from the message. Values are in lower case. If the value is right but starts with `-`, write it with an equals sign: `--exclude=-old/**`.

### CRA-E103

Two flags exclude each other, or a flag needs another one that is missing. For example, `--quick` leaves out dependencies, so it can't be used with `--with-deps`, and `--notify` only works with `--watch`.

**Fix:** Leave out one of the flags, or add the missing one.

### CRA-E104

The directory to analyze doesn't exist.

**Fix:** Check the path. It is relative to the directory that you run CRA in.

### CRA-E105

The command got too many or too few arguments. A path with spaces that isn't in quotes counts as several.

**Fix:** Put paths with spaces in quotes, and see `--help` of the command for what it takes.

## The configuration

### CRA-E201

The config file can't be read: it doesn't exist, you may not read it, or its name doesn't end with `.yaml`, `.json` or another format that CRA knows.

**Fix:** Check the path after `--config`. `code-review-assistant init --local` creates the config file `.cra.yaml` in the current directory.

### CRA-E202

The config file breaks the rules of its format, so none of it can be used. The message shows the line. If a bracket or quote is never closed, the mistake can be on an earlier line.

**Fix:** For YAML, indent with spaces and not tabs, line up the settings of a section, and put text with a colon or a special first character in quotes:

```yaml
custom_rules:
  regex:
    - name: no_todo
      pattern: "TODO: .*"
```

### CRA-E203

Settings have the wrong type, are out of range, or aren't one of the valid options. This includes custom rules, custom metrics, projects, `CRA_*` environment variables and the values of a preset file. Every mistake is listed, with its line.

**Fix:** Correct the values, and check them with `code-review-assistant config validate`. The README lists [all settings](../README.md#all-settings).

### CRA-E204

There is no preset with this name, or the preset file can't be read or has settings that a preset can't have.

**Fix:** Use `strict`, `standard` or `relaxed`, or the path of a file. A path needs a slash or ends with `.yaml` or `.yml`. `code-review-assistant show-preset strict` prints a preset to start from.

### CRA-E205

The `.cra-ignore` file can't be read or has an entry that isn't valid. Each entry needs at least a `type`.

**Fix:** Correct the line in the message, or use `analyze --no-ignore` to run without the file. `review` needs the file to be valid.

## The project

### CRA-E301

CRA finds the language of a project by its manifest file, such as `go.mod`, `requirements.txt`, `package.json` or `pom.xml`, and the directory has none.

**Fix:** Name the language with `analyze --language`, or with `language` in the config file, which `trends` uses too. If the projects are in directories below this one, give the directory of one, or use `analyze --project all`.

### CRA-E302

There are no files to analyze. Either the directory has none of this language, the exclude patterns leave them all out, or none could be parsed.

**Fix:** Check the path, `--language` and `--exclude`, and `exclude_patterns` in the config file. `--log-level trace` shows each path that is excluded.

### CRA-E303

`--project` names a project that the repository doesn't have.

**Fix:** Use one of the names in the message, or `all`.

### CRA-E304

`--project` found no projects in the directory.

**Fix:** Run CRA in the root of the repository. A project needs a manifest file and source files. For others, add an entry under `projects` in the config file.

### CRA-E305

`validate-rules` got a file whose extension belongs to no supported language.

**Fix:** Use a source file with one of the extensions in the message.

### CRA-E306

`--dep-graph-format` has no graph to write, because the dependencies could not be analyzed.

**Fix:** See the warnings above the error for the reason, and correct that first.

## Git

### CRA-E401

What you asked for needs git, and there is no `git` command in `PATH`.

**Fix:** Install it from [git-scm.com](https://git-scm.com/downloads). In a container, install its `git` package.

### CRA-E402

The directory isn't in a git repository, or git refuses to read it because it belongs to another user. The second is common in containers and CI.

**Fix:** Run CRA inside a repository, or create one with `git init`. If you trust a repository of another user, run `git config --global --add safe.directory <path>`.

### CRA-E403

git doesn't know the branch, tag or commit after `--since` or `--branch`.

**Fix:** Check the name with `git branch --all`. In CI often only one branch is there, so fetch the other one first, or use its remote name, such as `origin/main`.

### CRA-E404

`--branch` compares with the commit where your branch started, and the two have no commit in common. This is mostly a shallow clone, which lacks the older commits.

**Fix:** Fetch the full history: `git fetch --unshallow`, or `fetch-depth: 0` with `actions/checkout`.

### CRA-E405

The patch of `--diff-file` can't be read, isn't a unified diff, or doesn't match the files on disk.

**Fix:** Create it with `git diff > my.patch`, and apply it before you run CRA. If the files have changed since, create it again.

### CRA-E406

`core.hooksPath` points outside the repository, so the hooks would run in every repository that uses it.

**Fix:** Use `install-hooks --force` if you want that. Otherwise, remove the setting for this repository, or point it inside.

### CRA-E407

The repository has no commits yet, so there is no history to analyze.

**Fix:** Commit something first.

## Files and tools

### CRA-E501

A file can't be written: a report, a log, a hook or a config file. The message has the reason, such as `permission denied` or `is a directory`.

**Fix:** Choose another path with the flag in the message, or change the permissions.

### CRA-E502

The history of saved reports can't be opened or read.

**Fix:** Choose another directory with `--storage-path`, or `storage.path` in the config file, or make the directory writable. The default is `~/.cra`.

### CRA-E503

A flag needs another program that isn't installed: Graphviz for `--dep-graph-format svg`, or `notify-send` for `--notify` on Linux.

**Fix:** Install the program, or leave the flag out. `--dep-graph-format dot` works without Graphviz.

### CRA-E504

`review` is interactive, so its input and output have to be a terminal and not a pipe or a CI job.

**Fix:** Run it in a terminal, or use `analyze` for a report.

### CRA-E505

`init` or `install-hooks` would replace a file that is already there.

**Fix:** Look at the file first. `--force` overwrites it.

### CRA-E506

A source file for `validate-rules` can't be read.

**Fix:** Check the path and its permissions.

### CRA-E507

`--watch` can't watch the files. On Linux, the number of directories that a user can watch is limited.

**Fix:** Raise the limit with `sudo sysctl fs.inotify.max_user_watches=524288`, exclude directories with `--exclude`, or run `analyze` without `--watch`.

## Everything else

### CRA-E900

Something failed that CRA has no advice for. It can be a bug. The line that starts with `Details:` has the original error.

**Fix:** Run the command again with `--log-file cra.log`, and [report it](https://github.com/daniel-munoz/code-review-assistant/issues) with that file. A log has file paths, commands and settings, so have a look at it first.
