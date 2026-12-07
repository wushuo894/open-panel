import '@mdi/font/css/materialdesignicons.css'
import 'vuetify/styles'
import { createVuetify } from 'vuetify'

export default createVuetify({
  theme: {
    defaultTheme: 'openPanelLight',
    themes: {
      openPanelLight: {
        dark: false,
        colors: {
          background: '#f4f6f8',
          surface: '#ffffff',
          primary: '#161b22',
          secondary: '#1f2937',
          accent: '#38bdf8',
          error: '#dc2626',
          info: '#0284c7',
          success: '#16a34a',
          warning: '#d97706'
        }
      },
      openPanelDark: {
        dark: true,
        colors: {
          background: '#0c0f14',
          surface: '#141921',
          primary: '#e8edf3',
          secondary: '#f1f5f9',
          accent: '#38bdf8',
          error: '#f87171',
          info: '#38bdf8',
          success: '#34d399',
          warning: '#fbbf24'
        }
      }
    }
  },
  defaults: {
    VBtn: { rounded: 'lg' },
    VCard: { rounded: 'xl', elevation: 0 },
    VTextField: { variant: 'outlined', density: 'comfortable', rounded: 'lg' },
    VSelect: { variant: 'outlined', density: 'comfortable', rounded: 'lg' },
    VTextarea: { variant: 'outlined', density: 'comfortable', rounded: 'lg' },
    VAlert: { rounded: 'lg' }
  }
})
