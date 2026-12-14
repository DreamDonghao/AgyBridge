<script setup lang="ts">
import { ref } from 'vue'
import { Send } from 'lucide-vue-next'
import { api, request } from './api'

const selected = defineModel<string>({ required: true })
const props = defineProps<{
  busy: boolean
  task: (name: string, action: () => Promise<void>) => Promise<void>
  update: () => Promise<void>
}>()
const question = ref('')
const answer = ref('')
const streaming = ref(true)
const upload = ref<HTMLInputElement>()
function readImage(file: File) {
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result))
    reader.onerror = () => reject(new Error('无法读取图片'))
    reader.readAsDataURL(file)
  })
}

async function readStream(response: Response) {
  if (!response.ok) throw new Error((await response.json()).error.message)
  if (!response.body) throw new Error('缺少响应内容')
  const reader = response.body.pipeThrough(new TextDecoderStream()).getReader()
  let pending = ''
  try {
    while (true) {
      const { value, done } = await reader.read()
      if (done) throw new Error('流式响应意外中断')
      pending += value
      const frames = pending.split('\n\n')
      pending = frames.pop()!
      for (const frame of frames) {
        if (!frame.startsWith('data: ')) continue
        const data = frame.slice(6)
        if (data === '[DONE]') return
        const chunk = JSON.parse(data)
        if (chunk.error) throw new Error(chunk.error.message)
        answer.value += chunk.choices[0]?.delta.content ?? ''
      }
    }
  } finally {
    await reader.cancel()
  }
}

function test() {
  props.task('test', async () => {
    answer.value = ''
    const files = Array.from(upload.value?.files ?? [])
    if (files.length > 16 || files.reduce((total, file) => total + file.size, 0) >= 15 * 1024 * 1024)
      throw new Error('最多上传 16 张图片，总大小须小于 15 MiB')
    const text = question.value
    const images = await Promise.all(files.map(readImage))
    const content = images.length
      ? [{ type: 'text', text }, ...images.map(url => ({ type: 'image_url', image_url: { url } }))]
      : text
    const body = { model: selected.value, stream: streaming.value, messages: [{ role: 'user', content }] }
    if (body.stream) {
      await readStream(await request('test', body))
    } else {
      answer.value = (await api('test', body)).choices[0].message.content
    }
    await props.update()
  })
}
</script>

<template>
  <form @submit.prevent="test">
    <article>
      <h2>测试对话</h2>
      <label>模型<input required v-model="selected" list="models" /></label>
      <label
        >用户消息<textarea
          rows="4"
          required
          v-model="question"
          placeholder="输入一条测试消息"
        ></textarea>
      </label>
      <div class="row mt-4">
        <label>附加图片<input ref="upload" type="file" multiple accept="image/png,image/jpeg,image/webp,image/gif" /></label>
        <label>响应方式<select v-model="streaming"><option :value="true">流式</option><option :value="false">非流式</option></select></label>
      </div>
      <div class="row mt-4">
        <p>会消耗真实模型额度</p>
        <button class="primary" :disabled="busy">
          <Send />{{ busy ? '等待回复…' : '发送请求' }}
        </button>
      </div>
      <pre v-if="answer">{{ answer }}</pre>
    </article>
  </form>
</template>
