<script setup lang="ts">
import { paths } from "../icons";
defineProps<{ name: string; size?: number }>();
</script>
<template>
  <svg
    viewBox="0 0 24 24"
    :width="size ?? 24"
    :height="size ?? 24"
    xmlns="http://www.w3.org/2000/svg"
    fill="currentColor"
    aria-hidden="true"
  >
    <path :d="paths[name]" />
  </svg>
</template>
