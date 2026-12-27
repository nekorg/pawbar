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
        text: 'Getting Started',
        link: '/docs/getting-started',
      },
      {
        text: 'Nix',
        link: '/docs/nix',
      },
      {
        text: 'Compatibility',
        link: '/docs/compatibility',
      },
      {
        text: 'Configuration',
        link: '/docs/configuration',
      },
      {
        text: 'Modules',
        collapsed: false,
        base: '/docs/modules',
        link: '/',
        items: [
          { text: 'Backlight', link: '#backlight' },
          { text: 'Battery', link: '#battery' },
          { text: 'Bluetooth', link: '#bluetooth' },
          { text: 'Clock', link: '#clock' },
          { text: 'CPU', link: '#cpu' },
          { text: 'Custom', link: '#custom' },
          { text: 'Disk', link: '#disk' },
          { text: 'Gap', link: '#gap' },
          { text: 'Idle Inhibitor', link: '#idleinhibitor' },
          { text: 'Locale', link: '#locale' },
          { text: 'Mpris', link: '#mpris' },
          { text: 'Power Profiles', link: '#powerprofiles' },
          { text: 'RAM', link: '#ram' },
          { text: 'Session Controls', link: '#sessioncontrols' },
          { text: 'Tray', link: '#tray' },
          { text: 'Volume', link: '#volume' },
          { text: 'Wi-Fi', link: '#wifi' },
          { text: 'Window', link: '#window' },
          { text: 'Workspace', link: '#ws' },
        ]
      },
      {
        text: 'Effects',
        link: '/docs/effects',
      },
      {
        text: 'Plugins',
        link: '/docs/plugins',
      },
      {
        text: 'CLI',
        link: '/docs/cli',
      },
      {
        text: 'FAQ',
        link: '/docs/faq',
      },
      {
        text: 'Developing',
        items: [
          { text: 'Writing a module', link: '/docs/writing-a-module' },
          { text: 'Writing a plugin', link: '/docs/writing-a-plugin' },
          { text: 'Plugin protocol', link: '/docs/plugin-protocol' },
        ]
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



