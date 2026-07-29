<script lang="ts">
    interface Props {
        id?: string;
        value?: string;
        placeholder?: string;
        type?: string;
        required?: boolean;
        readonly?: boolean;
        class?: string;
        style?: string;
        oninput?: (e: Event) => void;
        onchange?: (e: Event) => void;
    }

    let { id, value = $bindable(''), placeholder = '', type = 'text', required = false, readonly = false, class: className = '', style = '', oninput, onchange }: Props = $props();
</script>

<input
    {id}
    class="custom-input {className}"
    {style}
    {type}
    {placeholder}
    {required}
    {readonly}
    bind:value
    {oninput}
    {onchange}
/>

<style>
    .custom-input {
        width: 100%;
        padding: 0.4375rem 0.75rem;
        background-color: var(--bg-surface);
        border: 1px solid var(--border-color);
        border-radius: var(--radius-md);
        color: var(--text-main);
        transition: all var(--transition-fast);
        outline: none;
    }

    .custom-input:focus {
        border-color: var(--primary);
        box-shadow: 0 0 0 2px var(--primary-focus);
    }
</style>
