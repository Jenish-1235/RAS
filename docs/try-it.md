# Try it in five minutes

Before you set anything up, see what RAS makes of one of your repositories. This needs no server, no token and no network, and it changes nothing.

## 1. Install `ras` on your computer

```sh
curl -fsSL https://ras.devcat.site/install.sh | sh
```

It picks the build for your machine (Linux or macOS, Intel or ARM), checks it against the published `SHA256SUMS`, and puts `ras` in `/usr/local/bin`, or `~/.local/bin` when that isn't writable. Set `RAS_INSTALL_DIR` to choose another folder. It changes nothing else, and refuses a download that doesn't match its checksum.

## 2. Point it at a repository

```sh
ras plan -dir path/to/your/repository
```

RAS reads the repository the way it would on the day you attach it: its Compose file, its Dockerfiles, its Kubernetes manifests, its language files. It says what it read of the repository as a whole, then for each service the `ras.yaml` it would write, with two lists under it:

- **RAS guessed:** each part of the file and where it came from, such as the Dockerfile that builds it or the port that Dockerfile exposes.
- **What RAS couldn't tell:** the questions a person answers, such as which service people open from outside, whether a mounted folder is data the service keeps, or which page answers when it works.

It reads only. Nothing is written to the repository, and nothing leaves your computer. `ras plan -write -dir …` puts the files in the checkout, for you to review; you don't need that to try it.

## What to look at

- **Is every service there?** Code RAS can't build is named with the reason, such as no Dockerfile, never left out silently.
- **Are the guesses right?** Each says where it came from, so a wrong one is easy to trace.
- **Are the questions the right ones?** When you attach the repository for real, RAS asks them at your terminal and writes your answers in.

If something looks wrong, that is worth knowing before anything else. RAS's drafting has been tested on open-source repositories, not on yours.
