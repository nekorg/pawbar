import { defineConfig } from 'vitepress'
import pawbar from 'vitepress-theme-pawbar/config'

// the install snippet names the newest published release; a deploy without
// one fails rather than ship a download link that 404s
async function latestRelease(): Promise<string> {
  const headers: Record<string, string> = { accept: 'application/vnd.github+json' }
  if (process.env.GITHUB_TOKEN) headers.authorization = `Bearer ${process.env.GITHUB_TOKEN}`
  try {
    const r = await fetch('https://api.github.com/repos/nekorg/pawbar/releases/latest', { headers })
    if (!r.ok) throw new Error(`github said ${r.status}`)
    return (await r.json()).tag_name
  } catch (e) {
    if (process.env.GITHUB_ACTIONS) throw new Error(`no published pawbar release: ${e}`)
    console.warn(`pawbar docs: no published release (${e}), using vX.Y.Z`)
    return 'vX.Y.Z'
  }
}

const version = await latestRelease()

// https://vitepress.dev/reference/site-config
export default defineConfig({
  extends: pawbar,
  title: "pawbar",
  description: "Kat vibes for your desktop",
  srcExclude: ['**/README.md'],
  cleanUrls: true,
  markdown: {
    config(md) {
      md.core.ruler.before('normalize', 'pawbar-version', (state) => {
        state.src = state.src.replaceAll('%PAWBAR_VERSION%', version)
      })
    },
  },
  vite: {
    server: {
      host: true,
    },
  },
  head: [
    [
      'link',
      { rel: 'icon', type: 'image/svg+xml', href: '/pawbar.svg' }
    ]
  ],
  themeConfig: {
    outline: [2, 3],
    search: { provider: 'local' },
    // https://vitepress.dev/reference/default-theme-config
    nav: [
      { text: 'Docs', link: '/docs/getting-started', activeMatch: "/docs/" },
    ],

    sidebar: [
      {
        text: 'Getting started',
        link: '/docs/getting-started',
      },
      {
        text: 'Features',
        link: '/docs/features',
      },
      {
        text: 'Examples',
        link: '/docs/examples',
      },
      {
        text: 'Install',
        link: '/docs/install',
      },
      {
        text: 'Compatibility',
        link: '/docs/compatibility',
      },
      {
        text: 'Configuration',
        collapsed: false,
        link: '/docs/configuration',
        items: [
          { text: 'Bar and monitors', link: '/docs/bar' },
          { text: 'Arranging modules', link: '/docs/arranging' },
          { text: 'Styling', link: '/docs/styling' },
          { text: 'Format strings', link: '/docs/format-strings' },
          { text: 'Mouse, menus and tooltips', link: '/docs/mouse' },
          { text: 'All options', link: '/docs/options' },
        ]
      },
      {
        text: 'Modules',
        collapsed: true,
        link: '/docs/modules',
        items: [
          { text: 'Backlight', link: '/docs/modules/backlight' },
          { text: 'Battery', link: '/docs/modules/battery' },
          { text: 'Bluetooth', link: '/docs/modules/bluetooth' },
          { text: 'Clock', link: '/docs/modules/clock' },
          { text: 'CPU', link: '/docs/modules/cpu' },
          { text: 'Disk', link: '/docs/modules/disk' },
          { text: 'Exec', link: '/docs/modules/exec' },
          { text: 'Idle inhibitor', link: '/docs/modules/idleinhibitor' },
          { text: 'Locale', link: '/docs/modules/locale' },
          { text: 'Media player', link: '/docs/modules/mpris' },
          { text: 'Memory', link: '/docs/modules/ram' },
          { text: 'Network speed', link: '/docs/modules/net' },
          { text: 'Power profiles', link: '/docs/modules/powerprofiles' },
          { text: 'Session menu', link: '/docs/modules/sessioncontrols' },
          { text: 'Tray', link: '/docs/modules/tray' },
          { text: 'Volume', link: '/docs/modules/volume' },
          { text: 'Wi-Fi', link: '/docs/modules/wifi' },
          { text: 'Window title', link: '/docs/modules/window' },
          { text: 'Workspaces', link: '/docs/modules/ws' },
        ]
      },
      {
        text: 'Effects',
        collapsed: false,
        link: '/docs/effects',
        items: [
          { text: 'Writing an effect', link: '/docs/writing-an-effect' },
        ]
      },
      {
        text: 'Plugins',
        collapsed: false,
        link: '/docs/plugins',
        items: [
          {
            text: 'Writing a plugin',
            link: '/docs/writing-a-plugin',
            items: [
              { text: 'Menus', link: '/docs/plugin-menus' },
              { text: 'Testing and publishing', link: '/docs/plugin-testing' },
            ]
          },
          {
            text: 'Reference',
            items: [
              { text: 'plugin.yaml', link: '/docs/plugin-yaml' },
              { text: 'Python SDK', link: '/docs/sdk-python' },
              { text: 'Go SDK', link: '/docs/sdk-go' },
              { text: 'Protocol', link: '/docs/plugin-protocol' },
            ]
          },
        ]
      },
      {
        text: 'Command line',
        link: '/docs/cli',
      },
      {
        text: 'How it works',
        link: '/docs/how-it-works',
      },
      {
        text: 'Troubleshooting',
        link: '/docs/faq',
      },
    ],

    socialLinks: [
      { icon: 'github', link: 'https://github.com/nekorg/pawbar' }
    ],

    editLink: {
      pattern: 'https://github.com/nekorg/pawbar/edit/main/docs/:path',
      text: 'Edit this page on Github'
    },

    footer: {
      message: 'Released under the BSD-3-Clause License.',
      copyright: 'Copyright © 2025 Harsh Sharma'
    }
  }
})



