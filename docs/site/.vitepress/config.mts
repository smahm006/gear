import { defineConfig } from 'vitepress'

const base = '/gear/'
const siteUrl = `https://smahm006.github.io${base}`

const sections = [
  { text: 'Getting started', link: '/getting-started/' },
  { text: 'User guide', link: '/guide/' },
  { text: 'Modules', link: '/modules/' },
  { text: 'Reference', link: '/reference/' },
]

export default defineConfig({
  title: 'Gear',
  description: 'Agentless configuration management in a single static binary.',
  lang: 'en-US',
  base,
  srcExclude: ['MAINTENANCE.md'],
  sitemap: { hostname: siteUrl },
  // An empty icon stops browsers requesting a missing /favicon.ico.
  head: [['link', { rel: 'icon', href: 'data:,' }]],

  transformPageData(pageData) {
    const path = pageData.relativePath
      .replace(/index\.md$/, '')
      .replace(/\.md$/, '.html')
    pageData.frontmatter.head ??= []
    pageData.frontmatter.head.push(['link', { rel: 'canonical', href: siteUrl + path }])
  },

  themeConfig: {
    nav: sections,
    // One list across all sections, so previous and next links cross them.
    sidebar: sections.map((section) =>
      section.link === '/getting-started/'
        ? {
            ...section,
            items: [
              { text: 'Your first playbook', link: '/getting-started/local' },
              { text: 'Your first SSH run', link: '/getting-started/ssh' },
            ],
          }
        : section.link === '/guide/'
          ? {
              ...section,
              items: [
                { text: 'Inventory', link: '/guide/inventory' },
                { text: 'Playbooks', link: '/guide/playbook' },
                { text: 'Tasks', link: '/guide/task' },
                { text: 'Roles', link: '/guide/role' },
              ],
            }
          : section,
    ),
    socialLinks: [{ icon: 'github', link: 'https://github.com/smahm006/gear' }],
    search: { provider: 'local' },
  },
})
