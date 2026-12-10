import { defineConfig, loadEnv } from 'vite';

export default defineConfig(({ mode }) => {
    const env = loadEnv(mode, process.cwd(), 'API_PROXY_TARGET');
    const backendUrl = env.API_PROXY_TARGET?.trim() || 'http://127.0.0.1:18080';

    return {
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
    };
});