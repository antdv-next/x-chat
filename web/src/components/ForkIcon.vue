<script setup lang="ts">
withDefaults(defineProps<{ size?: number | string }>(), { size: "1em" });
</script>

<template>
  <!-- Solid nodes keep the fork readable at 11px, where hollow rings collapse into blobs. -->
  <svg
    :width="size"
    :height="size"
    viewBox="1.5 1.5 13 13"
    fill="none"
    stroke="currentColor"
    stroke-width="1.6"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
    class="block flex-none"
  >
    <path d="M3.9 5.4v1.3a2 2 0 0 0 2 2h4.2a2 2 0 0 0 2-2V5.4" />
    <path d="M8 8.7v1.8" />
    <g fill="currentColor" stroke="none">
      <circle cx="3.9" cy="3.7" r="1.9" />
      <circle cx="12.1" cy="3.7" r="1.9" />
      <circle cx="8" cy="12.4" r="1.9" />
    </g>
  </svg>
</template>
