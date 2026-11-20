# RAS guide

RAS is release engineering for teams that run their own machines and GitLab: it writes and runs the pipeline, takes every build through your stages one step at a time, watches it, and takes it back when it is worse. People and AI agents use it through the same door, and everything either does is on the record.

Read in this order:

1. [What RAS is](what-is-ras.md): the model in one page.
2. [Try it in five minutes](try-it.md): see what RAS makes of your own repository. Nothing is installed on a server and nothing is sent anywhere.
3. [Install the server](install.md): one Linux machine, reached over your tailnet or a public name, then the machines it releases to.
4. [Prepare GitLab](prepare-gitlab.md): what your GitLab and its runners need.

Still to come in this guide: attaching a repository, a release from start to finish, agents, backup and restore, clusters and Cloudflare Workers, and the limits that are true today. Until then, the root [README](../README.md) covers them.
