# Flair

A docs theme for Heron: a compact one-row header with the site areas as tabs, content flat on the page, the current page tinted with the project colour, and a faint wash of that colour at the top of every page.

Heron ships it, so a site names it without installing anything:

```heron
site {
  theme = "heron:flair"
}
```

The folder, or the package once it's installed (`npm:@heron/theme-flair@1`), works too.

Flair sets surfaces, radii and sizes and leaves the accent to the site. A site that wants its own accent or logos keeps a theme of its own that extends Flair and sets only those:

```json
{
  "extends": "heron:flair",
  "tokens": "./tokens.json",
  "logo": "./logo.svg"
}
```
