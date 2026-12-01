import { defineConfig, type Plugin } from 'vite'
import vue from '@vitejs/plugin-vue'
import { extname, join, resolve } from 'node:path'
import { readdirSync, readFileSync, statSync, unlinkSync, writeFileSync } from 'node:fs'
import { gzipSync } from 'node:zlib'
import packageJson from './package.json'

const PRECOMPRESS_EXTENSIONS = new Set(['.js', '.css', '.svg', '.html'])
const PRECOMPRESS_MIN_BYTES = 1024

function gzipPrecompressPlugin(): Plugin {
  let outDir = resolve(__dirname, 'dist')
  return {
    name: 'xray-panel-gzip-precompress',
    apply: 'build',
    configResolved(config) {
      outDir = resolve(config.root, config.build.outDir)
    },
    closeBundle() {
      const walkAndCompress = (dir: string) => {
        for (const entry of readdirSync(dir, { withFileTypes: true })) {
          const fullPath = join(dir, entry.name)
          if (entry.isDirectory()) {
            walkAndCompress(fullPath)
            continue
          }
          if (!entry.isFile() || !PRECOMPRESS_EXTENSIONS.has(extname(entry.name).toLowerCase())) {
            continue
          }
          const raw = readFileSync(fullPath)
          if (raw.length < PRECOMPRESS_MIN_BYTES) {
            continue
          }
          const compressed = gzipSync(raw, { level: 9 })
          if (compressed.length < raw.length) {
            writeFileSync(`${fullPath}.gz`, compressed)
            unlinkSync(fullPath)
          }
        }
      }
      if (statSync(outDir, { throwIfNoEntry: false })?.isDirectory()) {
        walkAndCompress(outDir)
      }
    },
  }
}

export default defineConfig(({ command, mode }) => {
  const isEmbeddedProdBuild = command === 'build' && mode !== 'demo'

  return {
    base: './',
    plugins: [vue(), ...(isEmbeddedProdBuild ? [gzipPrecompressPlugin()] : [])],
    define: {
      'import.meta.env.VITE_APP_VERSION': JSON.stringify(`v${packageJson.version}`),
    },
    resolve: {
      alias: {
        '@': resolve(__dirname, 'src'),
      },
    },
    server: {
      port: 5173,
      proxy: {
        '/api': {
          target: 'http://127.0.0.1:9000',
          changeOrigin: true,
        },
      },
    },
    build: {
      outDir: 'dist',
      emptyOutDir: true,
      chunkSizeWarningLimit: 600,
      rollupOptions: {
        output: {
          manualChunks(id) {
            const normalizedId = id.replace(/\\/g, '/')
            if (normalizedId.includes('node_modules')) {
              if (normalizedId.includes('lucide-vue-next')) {
                return 'vendor-icons'
              }
              if (normalizedId.includes('qrcode.vue')) {
                return 'vendor-qrcode'
              }
              if (normalizedId.includes('axios')) {
                return 'vendor-utils'
              }
              if (normalizedId.includes('vue')) {
                return 'vendor-vue'
              }
              return 'vendor-libs'
            }
            if (normalizedId.includes('src/components/ui/')) {
              return 'ui-primitives'
            }
            if (
              normalizedId.includes('src/mock/index') ||
              normalizedId.includes('src/mock/state/') ||
              normalizedId.includes('src/mock/handlers/')
            ) {
              return 'mock-demo'
            }
          },
          chunkFileNames: 'assets/js/[name]-[hash].js',
          entryFileNames: 'assets/js/[name]-[hash].js',
          assetFileNames: 'assets/[ext]/[name]-[hash].[ext]',
        },
      },
    },
  }
})
