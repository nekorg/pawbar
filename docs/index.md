---
# https://vitepress.dev/reference/default-theme-home-page
layout: home

hero:
  name: pawbar
  text: "The status bar <em>that purrs.</em>"
  tagline: kitten panel based desktop status bar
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
    details: The whole bar is a floating kitty window. The tray menu? Kitty window. Power menu? Kitty window. Calendar? You guessed it.
    icon: 📟
  - title: Modules? Oh, we've got modules!
    details: A tray with menus (yes, still all kitty), battery, audio, backlight, Bluetooth, CPU/RAM/Disk and more. Supported wherever kitty is supported (almost).
    icon: "🧰"
  - title: One line and it works
    details: "Every module ships with sane defaults, so <code>- battery</code> is a complete config. Tweak just the bits you care about, the rest stays out of your way."
    icon: "🎨"
---

