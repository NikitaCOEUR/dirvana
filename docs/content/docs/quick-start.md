---
title: "Quick start"
description: "From nothing to a project that brings its own commands, in five minutes."
weight: 20
---

# Quick start

Five minutes from nothing to a project that brings its own commands. Dirvana must be [installed and hooked to your shell](../installation).

{{% steps %}}
1. ### Open a file in your project

   ```bash
   cd ~/shop
   dirvana init
   dirvana edit
   ```

   `init` writes a commented `.dirvana.yml`, and `edit` opens it in your `$EDITOR`.

2. ### Say what the project needs

   Replace its content with this:

   ```yaml {filename=".dirvana.yml"}
   aliases:
     up: docker compose up -d
     g: git

   functions:
     hello: echo "Hello, $1, from $COMPOSE_PROJECT_NAME"

   env:
     COMPOSE_PROJECT_NAME: shop
     PATH:
       prepend: [bin]
   ```

3. ### Let it in

   Nothing loads before you agree to it:

   ```console
   $ dirvana allow
   Authorized: /home/you/shop
     aliases    g, up
     functions  hello
     variables  COMPOSE_PROJECT_NAME, PATH
     ⚠️  PATH gets in front: /home/you/shop/bin
   ```

4. ### Walk in

   ```console
   $ cd .. && cd shop
   $ hello Ada
   Hello, Ada, from shop
   $ g che<TAB>
   checkout  cherry  cherry-pick
   ```

   `g` completes as `git` does, and scripts in `bin/` answer by their name.

5. ### Walk out

   ```console
   $ cd ..
   $ hello Ada
   bash: hello: command not found
   ```

   `PATH` and `COMPOSE_PROJECT_NAME` are as they were too.
{{% /steps %}}

## What to do next

- Commit `.dirvana.yml`: your colleagues get the same commands, whatever their shell. Each of them runs `dirvana allow` once.
- Put what you want in every project in the global config: `dirvana edit --global`.
- Find your stack in the [recipes](../recipes).
- Run `dirvana validate` when a config does not do what you expect. It names what is wrong in it.
