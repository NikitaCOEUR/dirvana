# The documentation site

Built with [Hugo](https://gohugo.io/) and the [hugo-book](https://github.com/alex-shpak/hugo-book) theme, published at <https://nikitacoeur.github.io/dirvana/>.

## See it locally

```bash
git submodule update --init      # the theme
aqua install --tags doc          # Hugo, at the version of aqua.yaml
cd docs && hugo server
```

Then open <http://localhost:1313/dirvana/>.

## Where things are

| | |
|---|---|
| `content/docs/` | The pages |
| `layouts/home.html`, `assets/home/` | The front page |
| `layouts/_partials/walk.html`, `assets/walk/` | The toy terminal, on the front page and through the `try` shortcode |
| `layouts/_shortcodes/` | The figures of "How it works" |
| `assets/styles/custom.css` | Colours and type, over the theme |
| `static/fonts/` | The fonts and their licences: nothing is loaded from another site |
| `design/` | Why dirvana is made as it is. Not on the site |

## Before you push

- `go test ./internal/config -run Docs` validates every config shown in the pages, the README and the examples.
- The toy terminal imitates dirvana's messages. When you change one in the code, change it in `assets/walk/walk.js`.

Pull requests build the site, and `main` publishes it.
