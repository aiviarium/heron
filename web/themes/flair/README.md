# Flair

A docs theme for Heron: a compact one-row header with the site areas as tabs, content flat on the page, the current page tinted with the project colour, and a faint wash of that colour at the top of every page.

Point a site at the folder, or at the package once it's installed:

```heron
site {
  theme = "npm:@heron/theme-flair@1"
}
```

Flair sets surfaces, radii and sizes and leaves the accent to the site. A site that wants its own accent or logos copies `flair.css` into its own theme package and lists it under `css`.
