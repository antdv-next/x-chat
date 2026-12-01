import { onBeforeUnmount, ref, watch, type Ref } from "vue";

const THINKING_PHRASES = [
  "正在整理思路",
  "翻找灵感中",
  "推演最优方案",
  "串联上下文线索",
  "大脑高速运转中",
  "正在拆解问题",
  "权衡实现细节",
  "校准逻辑边界",
  "梳理关键脉络",
  "在代码海洋里寻宝",
  "打磨回答细节",
  "酝酿清晰结论",
];

/**
 * Cycles through lively thinking phrases while `active` is true,
 * starting at a random phrase each activation and cleaning up on stop/unmount.
 */
export function useThinkingPhrase(active: Ref<boolean>, intervalMs = 2400): Ref<string> {
  const index = ref(Math.floor(Math.random() * THINKING_PHRASES.length));
  const phrase = ref(THINKING_PHRASES[index.value]);
  let timer: ReturnType<typeof setInterval> | null = null;

  function stop() {
    if (timer !== null) {
      clearInterval(timer);
      timer = null;
    }
  }

  function start() {
    stop();
    index.value = Math.floor(Math.random() * THINKING_PHRASES.length);
    phrase.value = THINKING_PHRASES[index.value];
    timer = setInterval(() => {
      index.value = (index.value + 1) % THINKING_PHRASES.length;
      phrase.value = THINKING_PHRASES[index.value];
    }, intervalMs);
  }

  watch(
    active,
    (isActive) => {
      if (isActive) start();
      else stop();
    },
    { immediate: true },
  );

  onBeforeUnmount(stop);

  return phrase;
}
