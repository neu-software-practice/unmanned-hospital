<script setup>
import { ref } from 'vue'
import { HeartPulse, ArrowRight, Stethoscope, UserRound } from '@lucide/vue'
import { api, busy, error, key, login, role, run } from './app'
import Patient from './Patient.vue'
import Doctor from './Doctor.vue'
const doctor = role === 'doctor',
  register = ref(false),
  username = ref(''),
  password = ref('')
const demo = import.meta.env.MODE === 'demo'
function authenticate() {
  run(async () => {
    const data = await api('/auth/' + role + (register.value ? '/register' : '/login'), {
      username: username.value,
      password: password.value,
    })
    const jwt = data[key] || data.token
    if (!jwt) throw Error('未收到登录令牌')
    localStorage.setItem(role + '_name', username.value)
    localStorage.setItem(key, jwt)
    location.replace('/' + role)
  })
}
</script>
<template>
  <div v-if="busy" class="progress"></div>
  <div v-if="error" role="alert" @click="error = ''">{{ error }}　×</div>
  <div v-if="login" class="login">
    <form class="panel stack" @submit.prevent="authenticate">
      <b class="brand"><HeartPulse /> 云诊室</b>
      <h1>{{ doctor ? '医生工作台' : register ? '创建患者账号' : '患者登录' }}</h1>
      <label
        >账号<input
          required
          v-model.trim="username"
          autocomplete="username"
          :placeholder="doctor ? '医生账号' : '患者账号'"
      /></label>
      <label
        >密码<input
          required
          type="password"
          v-model="password"
          :autocomplete="register ? 'new-password' : 'current-password'"
          placeholder="请输入密码"
      /></label>
      <button class="primary" :disabled="busy">
        {{ register ? '注册并进入' : '登录' }} <ArrowRight />
      </button>
      <button
        v-if="!doctor"
        type="button"
        @click="
          () => {
            register = !register
            error = ''
          }
        "
      >
        {{ register ? '返回登录' : '注册新患者' }}
      </button>
      <small v-if="demo"
        >离线演示 ·
        {{ doctor ? 'doc_li / doc_zhao / doc_zhang / doc_wang' : 'patient_zhang / patient_li' }} ·
        密码 123456</small
      >
      <a :href="doctor ? '/patient' : '/doctor'"
        ><component :is="doctor ? UserRound : Stethoscope" />{{
          doctor ? '患者入口' : '医生入口'
        }}</a
      >
    </form>
  </div>
  <template v-else><Patient v-if="!doctor" /><Doctor v-else /></template>
</template>
