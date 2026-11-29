package docs

// logoMark is the top bar's mark: the theme's logo, or nothing, so a site
// without a theme carries no brand but its title.
func (s *Site) logoMark() (mark, class string) {
	a := s.Opts.Assets
	th := s.Theme
	if th == nil || th.Logo == "" {
		return "", "logo"
	}
	class = "logo"
	if th.Wordmark {
		class += " wordmark"
	}
	if th.LogoLight == "" {
		return `<img class="mark" src="` + attr(a+th.Logo) + `" height="22" alt="">`, class
	}
	return `<img class="mark mark-dark" src="` + attr(a+th.Logo) + `" height="22" alt=""><img class="mark mark-light" src="` + attr(a+th.LogoLight) + `" height="22" alt="">`, class
}

// favicon links the theme's page icon, its light version where the
// reader's system prefers light, or nothing.
func (s *Site) favicon() string {
	th := s.Theme
	if th == nil || th.Icon == "" {
		return ""
	}
	a := s.Opts.Assets
	out := `<link rel="icon" href="` + attr(a+th.Icon) + `">`
	if th.IconLight != "" {
		out += `<link rel="icon" href="` + attr(a+th.IconLight) + `" media="(prefers-color-scheme: light)">`
	}
	return out
}

// lockup is the theme's large logo for a home page's heading, labelled
// with the heading's text, or "".
func (s *Site) lockup(alt string) string {
	th := s.Theme
	if th == nil || th.Lockup == "" {
		return ""
	}
	a := s.Opts.Assets
	if th.LockupLight == "" {
		return `<img class="lockup" src="` + attr(a+th.Lockup) + `" alt="` + attr(alt) + `">`
	}
	return `<img class="lockup mark-dark" src="` + attr(a+th.Lockup) + `" alt="` + attr(alt) + `"><img class="lockup mark-light" src="` + attr(a+th.LockupLight) + `" alt="` + attr(alt) + `">`
}
