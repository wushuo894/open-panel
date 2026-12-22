import {defineConfig} from 'vite'
import vue from '@vitejs/plugin-vue'
import vuetify from 'vite-plugin-vuetify'
import {VitePWA} from 'vite-plugin-pwa'
import viteCompression from 'vite-plugin-compression'

let serverHost = process.env['SERVER_HOST'];

export default defineConfig({
    base: './',
    plugins: [
        vue(),
        vuetify({autoImport: true}),
        VitePWA({
            registerType: 'autoUpdate',
            manifest: false,
            includeAssets: ['icons/icon.svg', 'icons/icon-192.png', 'icons/icon-512.png', 'assets/default-wallpaper.webp'],
            workbox: {
                cleanupOutdatedCaches: true,
                clientsClaim: true,
                skipWaiting: true,
                // 不预缓存 index.html，避免升级后旧 SW 用缓存优先返回旧 HTML 导致资源 404 白屏
                globPatterns: ['assets/*.{js,css,woff2}'],
                navigateFallback: null,
                runtimeCaching: [
                    {
                        urlPattern: ({request, url}) => request.mode === 'navigate' && !url.pathname.startsWith('/api/'),
                        handler: 'NetworkFirst',
                        options: {
                            cacheName: 'open-panel-pages',
                            networkTimeoutSeconds: 4,
                            expiration: {maxEntries: 4, maxAgeSeconds: 86400}
                        }
                    },
                    {
                        urlPattern: /\/api\/public\/panel/,
                        handler: 'NetworkFirst',
                        options: {
                            cacheName: 'open-panel-public',
                            networkTimeoutSeconds: 4,
                            expiration: {maxEntries: 4, maxAgeSeconds: 86400}
                        }
                    }
                ]
            }
        }),
        viteCompression({
            algorithm: 'gzip',
            ext: '.gz',
            threshold: 10240,
            deleteOriginFile: false
        }),
        viteCompression({
            algorithm: 'brotliCompress',
            ext: '.br',
            threshold: 10240,
            deleteOriginFile: false
        })
    ],
    server: {
        port: 37788,
        proxy: {
            '/api': {
                target: serverHost ? serverHost : 'http://127.0.0.1:57788',
                changeOrigin: true,
                secure: false
            },
            '/assets/uploads': {
                target: serverHost ? serverHost : 'http://127.0.0.1:57788',
                changeOrigin: true,
                secure: false
            },
            '/manifest.webmanifest': {
                target: serverHost ? serverHost : 'http://127.0.0.1:57788',
                changeOrigin: true,
                secure: false
            }
        }
    },
    build: {
        outDir: 'dist',
        sourcemap: false
    }
})
