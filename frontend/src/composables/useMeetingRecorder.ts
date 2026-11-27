import { getCurrentInstance, onBeforeUnmount, ref } from 'vue';

/**
 * 边录边传：麦克风录音按固定时长切片，录的同时逐片上传。
 *
 * 与 `useVoiceInput` 的关键差别：那边整段录完再转写，这边每片立刻发给后端，
 * 所以录音中途断网也只丢当前那一片。状态机的骨架（getUserMedia → MediaRecorder
 * → 释放轨道 → 代次计数）直接沿用 `useVoiceInput` 的成熟做法。
 */
export type MeetingRecorderState = 'idle' | 'recording' | 'uploading' | 'done' | 'failed';

export interface MeetingRecorderOptions {
  /** 当前录音 id；为 null 时不开始（还没建记录）。 */
  recordingId: () => string | null;
  /** 分片时长。30 秒 opus 远小于后端 8MB 上限。 */
  chunkMs?: number;
  upload?: (id: string, seq: number, blob: Blob, startMs: number) => Promise<void>;
  finalize?: (id: string) => Promise<void>;
}

/** 与后端 `meetingrecording.MicChunkMs` 保持一致。 */
export const DEFAULT_CHUNK_MS = 30_000;

const ELAPSED_TICK_MS = 200;

/**
 * 默认上传：multipart 的 file/start_ms。
 *
 * 动态 import 而不是顶层 import —— `api/workbench.ts` 会拉起 axios 与 i18n
 * （i18n 顶层读 localStorage/window），在 `tsx --test` 里加载不起来。
 */
const defaultUpload: NonNullable<MeetingRecorderOptions['upload']> = async (id, seq, blob, startMs) => {
  const { putMeetingChunk } = await import('@/api/workbench');
  const form = new FormData();
  form.append('file', blob, `chunk-${seq}.webm`);
  form.append('start_ms', String(startMs));
  await putMeetingChunk(id, seq, form);
};

const defaultFinalize: NonNullable<MeetingRecorderOptions['finalize']> = async (id) => {
  const { finalizeMeetingRecording } = await import('@/api/workbench');
  await finalizeMeetingRecording(id);
};

export function useMeetingRecorder(options: MeetingRecorderOptions) {
  const chunkMs = Math.max(1, options.chunkMs ?? DEFAULT_CHUNK_MS);
  const upload = options.upload ?? defaultUpload;
  const finalize = options.finalize ?? defaultFinalize;

  const state = ref<MeetingRecorderState>('idle');
  const elapsedMs = ref(0);
  const uploadedChunks = ref(0);
  const pendingChunks = ref(0);

  let stream: MediaStream | null = null;
  let recorder: MediaRecorder | null = null;
  let tickTimer: ReturnType<typeof setInterval> | null = null;
  let startedAt: number | null = null;
  let resolveStop: (() => void) | null = null;
  let disposed = false;
  // 第一处上传失败的原因。记下来后不再发起 finalize（半份录音转写没有意义），
  // 已上传的分片留在后端，可按 seq 续传。
  let failure: unknown = null;
  // 串行上传链：MediaRecorder 的 timeslice 按时间触发，并发上传会让
  // seq→offset 的对应关系与到达顺序打架。
  let queue: Promise<void> = Promise.resolve();
  let nextSeq = 0;
  // 本次录音的 id 在 start() 时定下来：片是异步发的，中途再读 getter 可能已经变了。
  let activeId: string | null = null;
  // 麦克风真的开起来过（MediaRecorder 已创建）。用来区分「录到一半失败」与
  // 「连麦克风都没打开」：后者不该在 stop() 时去 finalize 一条空录音。
  let captureStarted = false;
  // 使 dispose 之后仍在飞的 async 收尾失效。
  let generation = 0;

  const clearTimers = () => {
    if (tickTimer) clearInterval(tickTimer);
    tickTimer = null;
  };

  const releaseStream = () => {
    stream?.getTracks().forEach((track) => track.stop());
    stream = null;
  };

  const enqueue = (blob: Blob) => {
    const id = activeId;
    if (!id) return;
    const index = nextSeq++;
    const startMs = index * chunkMs;
    pendingChunks.value += 1;
    queue = queue.then(async () => {
      try {
        await upload(id, index, blob, startMs);
        uploadedChunks.value += 1;
      } catch (err) {
        // 记下第一处失败并立刻让 UI 知道；后面的片照常排队上传，
        // 能落一片是一片（后端按 seq 幂等，重传按 seq 覆盖语义续传）。
        if (!failure) {
          failure = err;
          if (state.value === 'recording') state.value = 'failed';
        }
      } finally {
        pendingChunks.value = Math.max(0, pendingChunks.value - 1);
      }
    });
  };

  const stopRecorder = () => {
    if (recorder && recorder.state !== 'inactive') recorder.stop();
  };

  /**
   * 等上传队列排空。
   *
   * 循环而不是只 await 一次：浏览器 stop 之后还会补发最后一片（ondataavailable
   * 晚于本次 await 到达），那一片会挂到新的 queue 尾巴上。
   */
  const drain = async () => {
    for (let guard = 0; guard < 1000; guard += 1) {
      await queue;
      if (pendingChunks.value === 0) return;
    }
  };

  const start = async () => {
    if (disposed || state.value === 'recording' || state.value === 'uploading') return;
    const id = options.recordingId();
    if (!id) {
      state.value = 'failed';
      return;
    }
    const current = ++generation;
    const isCurrent = () => !disposed && generation === current;

    failure = null;
    nextSeq = 0;
    activeId = id;
    captureStarted = false;
    queue = Promise.resolve();
    uploadedChunks.value = 0;
    pendingChunks.value = 0;
    elapsedMs.value = 0;
    state.value = 'idle';

    // 先确认浏览器能力再要麦克风：不支持时不该弹出权限提示。
    if (typeof MediaRecorder === 'undefined' || !navigator.mediaDevices?.getUserMedia) {
      state.value = 'failed';
      return;
    }

    try {
      stream = await navigator.mediaDevices.getUserMedia({
        audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true },
      });
    } catch {
      if (isCurrent()) state.value = 'failed';
      return;
    }
    if (!isCurrent()) {
      releaseStream();
      return;
    }

    const active = new MediaRecorder(stream);
    recorder = active;
    captureStarted = true;
    active.ondataavailable = (event: BlobEvent) => {
      if (event.data && event.data.size > 0) enqueue(event.data);
    };
    active.onstart = () => {
      if (!isCurrent()) return;
      const begin = Date.now();
      startedAt = begin;
      state.value = 'recording';
      tickTimer = setInterval(() => {
        elapsedMs.value = Date.now() - begin;
      }, ELAPSED_TICK_MS);
    };
    active.onstop = () => {
      if (startedAt !== null) elapsedMs.value = Date.now() - startedAt;
      startedAt = null;
      clearTimers();
      recorder = null;
      releaseStream();
      const done = resolveStop;
      resolveStop = null;
      done?.();
    };
    // timeslice 交给浏览器自己切：ondataavailable 每 chunkMs 来一片。
    active.start(chunkMs);
  };

  const stop = async () => {
    // failed 也允许收尾：某一片上传失败时录音还在继续，用户点「结束」要能停掉
    // 麦克风并释放资源；后面的片照样上传（保留已录内容），但不 finalize。
    if (state.value !== 'recording' && state.value !== 'failed') return;
    // 麦克风都没开起来（permission/device 失败）时没有可收尾的东西，更不能
    // 对一条没有任何分片的录音调 finalize —— 后端会以 400 拒绝。
    if (!captureStarted) return;
    const current = generation;
    // 先切到 uploading：录音已停，队列里可能还有片在飞。
    if (!failure) state.value = 'uploading';
    const pending = recorder;
    if (pending && pending.state !== 'inactive') {
      // 浏览器保证 onstop 之前把最后一片 emit 出来，所以等 onstop 完再排空队列
      // 就不会漏掉尾片。
      await new Promise<void>((resolve) => {
        resolveStop = resolve;
        pending.stop();
      });
    } else {
      // 已经停了却没等到 onstop（设备被拔出等）：不再等回调，自己收尾。
      recorder = null;
      clearTimers();
      releaseStream();
    }
    // queue 内部已吞掉异常，这里只会等到排空。
    await drain();
    if (disposed || generation !== current) return;
    if (failure) {
      state.value = 'failed';
      return;
    }
    if (!activeId) {
      state.value = 'failed';
      return;
    }
    try {
      await finalize(activeId);
    } catch {
      if (!disposed && generation === current) state.value = 'failed';
      return;
    }
    if (disposed || generation !== current) return;
    state.value = 'done';
  };

  if (getCurrentInstance()) {
    onBeforeUnmount(() => {
      disposed = true;
      ++generation;
      clearTimers();
      stopRecorder();
      releaseStream();
      // 别让正在 await stop() 的那个 promise 永远挂着。
      const done = resolveStop;
      resolveStop = null;
      done?.();
    });
  }

  return { state, elapsedMs, uploadedChunks, pendingChunks, start, stop };
}
