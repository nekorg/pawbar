---
# https://vitepress.dev/reference/default-theme-home-page
layout: home

hero:
  name: pawbar
  text: "The status bar <em>that purrs.</em>"
  tagline: a status bar where every surface is a kitty window
  actions:
    - theme: brand
      text: Getting Started
      link: /docs/getting-started
    - theme: alt
      text: Configure
      link: /docs/configuration
  image:
    src: /pawbar.svg
    alt: pawbar

features:
  - title: Wait, it's all kitty? Always has been!
    details: The bar is a kitty window. The tray menu? Kitty window. Power menu? Kitty window. Calendar? You guessed it. One pawbar and one kitty run every one of them.
    icon: 📟
  - title: Modules? Oh, we've got modules!
    details: "A tray with menus (yes, still kitty), battery, audio, backlight with DDC/CI, Bluetooth, workspaces, media, CPU/RAM/disk and more. Missing one? <a href=\"/docs/writing-a-module\">Write it</a>."
    icon: "🧰"
  - title: One line and it works
    details: "Every module ships sane defaults, so <code>- battery</code> is a complete config. Tweak the bits you care about, save, and the bar reloads."
    icon: "🎨"
  - title: Shaders, because why the hell not
    details: "Ripples where you click, a glow where you hover, a spring when you switch workspaces. GPU shaders on a status bar. Off by default, like all bad ideas."
    icon: "✨"
---

