<script setup>
import { ref, watch, nextTick } from 'vue'
import Photo from './Photo.vue'
import { role } from './auth'
import { formatDate } from './formats'
const props = defineProps(['view'])
const stream = ref()
watch(
  () => [props.view.session_id, props.view.messages?.length],
  async () => {
    await nextTick()
    if (stream.value) stream.value.scrollTop = stream.value.scrollHeight
  },
  { immediate: true },
)
</script>
<template>
  <div class="thread" ref="stream">
    <article
      v-for="(m, i) in view.messages"
      :key="i"
      :class="{ mine: (m.role === 'assistant') === (role === 'doctor') }"
    >
      <small
        >{{
          m.role === 'assistant'
            ? view.doctor_name || '接诊方'
            : m.role === 'exam_upload'
              ? '检查报告'
              : '患者'
        }}　{{ m.created_at_ms ? formatDate(m.created_at_ms) : '' }}</small
      >
      <div>{{ m.content }}<Photo v-for="id in m.media_ids" :key="id" :id /></div>
    </article>
    <section v-if="view.exam_advice" class="warning">
      <b>建议线下检查 · {{ view.exam_advice.preliminary_judgment }}</b>
      <p>{{ view.exam_advice.suggested_exams?.join('、') }}</p>
      {{ view.exam_advice.advice }}
    </section>
    <div v-if="view.diagnosis || view.advice" class="info">
      {{ view.diagnosis }}　{{ view.advice }}
    </div>
    <div v-if="view.prescription && role === 'doctor'">
      <h3>{{ view.prescription.diagnosis }}</h3>
      <p v-for="d in view.prescription.items">
        {{ d.drug_name }} {{ d.spec }} × {{ d.boxes }} 盒 · {{ d.dosage }} {{ d.frequency }}
        {{ d.duration }}
      </p>
      {{ view.prescription.advice }}
    </div>
  </div>
</template>
