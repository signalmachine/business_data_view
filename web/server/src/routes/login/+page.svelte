<script lang="ts">
    import { goto } from '$app/navigation';
    import { base } from '$app/paths';
    import { api } from '$lib/api';
    import Button from '$lib/components/Button.svelte';
    import Input from '$lib/components/Input.svelte';
    import Badge from '$lib/components/Badge.svelte';

    let username = $state('');
    let password = $state('');
    let loading = $state(false);
    let errorMessage = $state('');

    async function handleLogin(e: SubmitEvent) {
        e.preventDefault();
        loading = true;
        errorMessage = '';

        try {
            const res = await api.auth.login(username, password);
            if (res && res.token) {
                localStorage.setItem('jwt_token', res.token);
                goto(`${base}/dashboard/overview`);
                return;
            }
            errorMessage = 'Invalid username or password. Please try again.';
        } catch (err: any) {
            errorMessage = err.message || 'Invalid username or password. Please try again.';
        } finally {
            loading = false;
        }
    }
</script>

<div class="login-container">
    <div class="login-card">
        <div class="login-header">
            <div class="brand-logo">
                <span class="status-pulse"></span>
                <span class="brand-title">Tally View</span>
            </div>
            <h1 class="login-title">Sign In to Enterprise Portal</h1>
            <p class="login-subtitle">Double-entry accounting analytics & statutory compliance</p>
        </div>

        {#if errorMessage}
            <div class="error-banner">
                <Badge variant="error">Authentication Failed</Badge>
                <span>{errorMessage}</span>
            </div>
        {/if}

        <form onsubmit={handleLogin} class="login-form">
            <div class="form-field">
                <label for="username">Username / Email</label>
                <Input id="username" placeholder="user@company.com" bind:value={username} required />
            </div>

            <div class="form-field">
                <label for="password">Password</label>
                <Input id="password" type="password" placeholder="••••••••" bind:value={password} required />
            </div>

            <Button variant="primary" type="submit" disabled={loading}>
                {loading ? 'Authenticating...' : 'Sign In'}
            </Button>
        </form>
    </div>
</div>

<style>
    .login-container {
        min-height: 100vh;
        display: flex;
        align-items: center;
        justify-content: center;
        background-color: var(--bg-app);
        padding: 1.5rem;
    }

    .login-card {
        width: 100%;
        max-width: 400px;
        background-color: var(--bg-surface);
        border: 1px solid var(--border-color);
        border-radius: var(--radius-lg);
        box-shadow: var(--shadow-md);
        padding: 2rem;
    }

    .login-header {
        margin-bottom: 1.5rem;
    }

    .brand-logo {
        display: flex;
        align-items: center;
        gap: 0.5rem;
        margin-bottom: 1rem;
    }

    .brand-title {
        font-weight: 700;
        font-size: 1.125rem;
        color: var(--text-main);
    }

    .login-title {
        font-size: 1.25rem;
        font-weight: 700;
        color: var(--text-main);
    }

    .login-subtitle {
        font-size: 0.8125rem;
        color: var(--text-muted);
        margin-top: 0.25rem;
    }

    .error-banner {
        display: flex;
        align-items: center;
        gap: 0.5rem;
        padding: 0.75rem;
        background-color: var(--error-bg);
        border-radius: var(--radius-md);
        margin-bottom: 1rem;
        font-size: 0.8125rem;
    }

    .login-form {
        display: flex;
        flex-direction: column;
        gap: 1rem;
    }

    .form-field {
        display: flex;
        flex-direction: column;
        gap: 0.375rem;
    }

    .form-field label {
        font-size: 0.75rem;
        font-weight: 600;
        text-transform: uppercase;
        color: var(--text-muted);
        letter-spacing: 0.04em;
    }

    .login-footer {
        margin-top: 1.5rem;
        padding-top: 1rem;
        border-top: 1px solid var(--border-color);
        text-align: center;
    }

    .btn-dev {
        background: none;
        border: none;
        color: var(--primary);
        font-size: 0.8125rem;
        font-weight: 500;
        cursor: pointer;
    }

    .btn-dev:hover {
        text-decoration: underline;
    }
</style>
