import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

// Build target must stay compatible with Chrome/Edge 109 on Windows 7.
export default defineConfig({
  plugins: [react()],
  base: '/',
  build: {
    outDir: '../internal/webui/dist',
    emptyOutDir: true,
    target: ['es2020', 'chrome87', 'firefox78', 'safari14'],
    sourcemap: false,
    chunkSizeWarningLimit: 1200,
  },
  server: {
    port: 5173,
    proxy: {
      '/api': 'http://127.0.0.1:8765',
    },
  },
});
