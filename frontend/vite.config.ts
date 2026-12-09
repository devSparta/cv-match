import { defineConfig } from 'vite';

const backendUrl = process.env.API_PROXY_TARGET || 'http://127.0.0.1:18080';

export default defineConfig({
    server: {
        host: '0.0.0.0',
        port: 5173,
        strictPort: true,

        allowedHosts: ['frontend'],

        watch: {
            usePolling: true,
            interval: 300,
        },

        proxy: {
            '/api': {
                target: backendUrl,
                changeOrigin: true,
            },

            '/health': {
                target: backendUrl,
                changeOrigin: true,
            },
        },
    },
});