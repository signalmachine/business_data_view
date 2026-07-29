import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';

export default defineConfig({
	plugins: [svelte()],
	build: {
		outDir: 'dist',
		emptyOutDir: true
	},
	server: {
		port: 5174,
		proxy: {
			'/api': {
				target: 'http://127.0.0.1:9090',
				changeOrigin: true
			}
		}
	}
});
