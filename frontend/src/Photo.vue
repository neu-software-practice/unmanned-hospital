<script setup>
import { ref, onUnmounted } from 'vue'
import { api } from './auth'
import { busy, error } from './requests'
import Modal from './Modal.vue'
const props = defineProps(['id'])
const src = ref(''),
  zoom = ref(false),
  failed = ref(false)
let gone = false
api('/media/images/' + encodeURIComponent(props.id))
  .then((blob) => {
    if (!gone) src.value = URL.createObjectURL(blob)
  })
  .catch(() => (failed.value = true))
onUnmounted(() => {
  gone = true
  if (src.value) URL.revokeObjectURL(src.value)
})
</script>
<template>
  <img v-if="src" class="thumb" alt="查看原图" :src @click="zoom = true" /><small v-else>{{
    failed ? '图片不可用' : '加载中…'
  }}</small>
  <Modal :busy v-model:error="error" v-if="zoom" title="原图" @close="zoom = false"
    ><img :src style="width: 100%"
  /></Modal>
</template>
