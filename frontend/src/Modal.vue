<script setup>
import { onMounted, ref, onBeforeUnmount } from 'vue'
import { X } from '@lucide/vue'
defineProps(['title', 'busy'])
const error = defineModel('error')
const emit = defineEmits(['close'])
const modal = ref()
onMounted(() => modal.value.showModal())
onBeforeUnmount(() => {
  error.value = ''
})
</script>
<template>
  <dialog ref="modal" @cancel.prevent="!busy && emit('close')">
    <div class="row">
      <h2>{{ title }}</h2>
      <button aria-label="关闭" :disabled="busy" @click="emit('close')"><X /></button>
    </div>
    <p v-if="error" class="danger">{{ error }}</p>
    <slot />
  </dialog>
</template>
