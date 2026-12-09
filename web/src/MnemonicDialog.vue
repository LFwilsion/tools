<script setup>
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { ScanFace, X } from 'lucide-vue-next'

defineProps({ title: String, pin: Boolean })
const emit = defineEmits(['close'])
const modal = ref(null)
function backdrop(event) {
  if (event.target !== modal.value) return
  const rect = modal.value.getBoundingClientRect()
  if (event.clientX < rect.left || event.clientX > rect.right || event.clientY < rect.top || event.clientY > rect.bottom) emit('close')
}
onMounted(() => modal.value.showModal())
onBeforeUnmount(() => modal.value?.close())
</script>

<template>
  <dialog ref="modal" class="dialog" :class="{ 'pin-dialog': pin }" aria-labelledby="mnemonic-dialog-title" @cancel.self.prevent="$emit('close')" @click="backdrop">
    <header class="dialog-head"><span v-if="pin" class="pin-mark" aria-hidden="true"><ScanFace :size="32" :stroke-width="1.5" /></span><h2 id="mnemonic-dialog-title">{{ title }}</h2><button class="icon-button" aria-label="关闭" @click="$emit('close')"><X :size="19" /></button></header>
    <slot />
  </dialog>
</template>

<style scoped>
.dialog { width: min(550px, calc(100vw - 28px)); }
.pin-dialog { width: min(356px, calc(100vw - 32px)); }
.pin-dialog .dialog-head { position: relative; flex-direction: column; justify-content: center; gap: 14px; padding: 30px 24px 0; border: 0; }
.pin-dialog .dialog-head .icon-button { position: absolute; top: 8px; right: 8px; }
.pin-mark { color: var(--green); background: var(--pale); width: 58px; height: 58px; border-radius: 50%; display: grid; place-items: center; }
.pin-dialog h2 { font-size: 21px; }
</style>
