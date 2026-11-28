import { getCurrentInstance, onBeforeUnmount, ref } from 'vue';

/**
 * 边录边传：麦克风录音按固定时长切片，录的同时逐片上传。
 *
 * 与 `useVoiceInput` 的关键差别：那边整段录完再转写，这边每片立刻发给后端，
 * 所以录音中途断网也只丢当前那一片。状态机的骨架（getUserMedia → MediaRecorder
 * → 释放轨道 → 代次计数）直接沿用 `useVoiceInput` 的成熟做法，包括它用
 * `preparing` 态兜住「权限提示期间用户已经点了停止」的那个坑。
 */
export type MeetingRecorderState =
  | 'idle'
  | 'preparing'
  | 'recording'
  | 'uploading'
  | 'done'
  | 'failed';

/**
 * 失败原因。`state === 'failed'` 时给 UI 一个可区分的理由：
 * - unsupported：浏览器没有 getUserMedia/MediaRecorder
 * - permission：麦克风权限被拒或设备错误
 * - no-recording：还没建录音记录（recordingId() 返回 null）
 * - network：某一片上传失败
 * - backpressure：网络跟不上录制速度，队列积压到上限
 * - finalize：收尾请求失败
 */
export type MeetingRecorderFailureReason =
  | 'unsupported'
  | 'permission'
  | 'no-recording'
  | 'network'
  | 'backpressure'
  | 'finalize';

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

/**
 * 串行上传队列的积压上限（片）。
 *
 * 为什么是 5：一片 30 秒的 opus 大约 60–100KB，后端单片上限 8MB，一次正常网络
 * 在 150 秒内必然能清掉 5 片。超过这个数说明带宽已经追不上录制速度，
 * 这时候继续排队毫无意义——浏览器只会把 blob 一直堆在内存里（录一小时就是
 * 120 片），最终要么 OOM 要么整段录音一起丢。与其静默涨内存，不如停下来
 * 明确告诉用户「网络跟不上」，已上传的分片仍留在后端。
 */
export const MAX_PENDING_CHUNKS = 5;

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

/**
 * 一次录音尝试（take）。所有可变状态挂在 take 上而不是闭包里，这样旧 take 的
 * 异步收尾（上传、onstop）发现自己已经不是 `active` 时可以直接放弃，
 * 不会往新一代录音的计数器里加数。
 */
interface Take {
  gen: number;
  id: string;
  stream: MediaStream | null;
  recorder: MediaRecorder | null;
  nextSeq: number;
  queue: Promise<void>;
  pending: number;
  uploaded: number;
  /** MediaRecorder 真的创建过（区分「录到一半失败」与「麦克风没打开」）。 */
  started: boolean;
  startedAt: number | null;
  /** stop() 等待 onstop 的唤醒回调；teardown 时也要唤醒，别让 stop() 永久挂着。 */
  onStopped: (() => void) | null;
}

export function useMeetingRecorder(options: MeetingRecorderOptions) {
  const chunkMs = Math.max(1, options.chunkMs ?? DEFAULT_CHUNK_MS);
  const upload = options.upload ?? defaultUpload;
  const finalize = options.finalize ?? defaultFinalize;

  const state = ref<MeetingRecorderState>('idle');
  const elapsedMs = ref(0);
  const uploadedChunks = ref(0);
  const pendingChunks = ref(0);
  const failureReason = ref<MeetingRecorderFailureReason | null>(null);

  // 当前这次录音。null 表示没有在进行的尝试。
  let active: Take | null = null;
  let tickTimer: ReturnType<typeof setInterval> | null = null;
  let disposed = false;
  // 使 dispose / 换代之后仍在飞的 async 收尾失效。
  let generation = 0;
  // getUserMedia 等待期间用户点了 stop：拿到流之后立刻关掉，绝不建 recorder。
  let releasedWhilePreparing = false;

  const clearTimers = () => {
    if (tickTimer) clearInterval(tickTimer);
    tickTimer = null;
  };

  const releaseStream = (take: Take) => {
    take.stream?.getTracks().forEach((track) => track.stop());
    take.stream = null;
  };

  /** 停掉一次尝试的所有资源；幂等，可以对已经收尾过的 take 再调用。 */
  const teardown = (take: Take) => {
    clearTimers();
    const raw = take.recorder;
    take.recorder = null;
    take.startedAt = null;
    if (raw && raw.state !== 'inactive') raw.stop();
    // onstop 里也会 release，这里再兜一次：有的浏览器设备被拔出后不发 onstop。
    releaseStream(take);
    const done = take.onStopped;
    take.onStopped = null;
    done?.();
  };

  const enqueue = (take: Take, blob: Blob) => {
    // 旧代次的分片不再接收：新一次录音已经接管了计数器。
    if (take !== active) return;
    if (take.pending >= MAX_PENDING_CHUNKS) {
      // 背压：队列已经积压到上限，继续录只会继续产片。
      // 停麦 + 明确 failed，比静默涨内存好（见 MAX_PENDING_CHUNKS 注释）。
      if (!failureReason.value) failureReason.value = 'backpressure';
      if (state.value !== 'failed') state.value = 'failed';
      const raw = take.recorder;
      if (raw && raw.state !== 'inactive') raw.stop();
      return;
    }
    const index = take.nextSeq++;
    const startMs = index * chunkMs;
    take.pending += 1;
    pendingChunks.value = take.pending;
    // 代次在闭包创建时捕获：旧 take 的上传晚到，也不能给新 take 计数或报错。
    const gen = take.gen;
    const isCurrent = () => !disposed && active === take && generation === gen;
    take.queue = take.queue.then(async () => {
      try {
        await upload(take.id, index, blob, startMs);
        if (!isCurrent()) return;
        take.uploaded += 1;
        uploadedChunks.value = take.uploaded;
      } catch {
        // 记下第一处失败并立刻让 UI 知道；后面的片照常排队上传，
        // 能落一片是一片（后端按 seq 幂等，重传按 seq 覆盖语义续传）。
        if (!isCurrent()) return;
        if (failureReason.value === null) {
          failureReason.value = 'network';
          if (state.value === 'recording') state.value = 'failed';
        }
      } finally {
        take.pending = Math.max(0, take.pending - 1);
        if (isCurrent()) pendingChunks.value = take.pending;
      }
    });
  };

  /**
   * 等本次尝试的上传队列排空。
   *
   * 循环而不是只 await 一次：浏览器 stop 之后还会补发最后一片（ondataavailable
   * 晚于本次 await 到达），那一片会挂到新的 queue 尾巴上。
   */
  const drain = async (take: Take) => {
    for (let guard = 0; guard < 1000; guard += 1) {
      await take.queue;
      if (take.pending === 0) return;
    }
  };

  const start = async () => {
    if (disposed) return;
    // 正在开麦：绝不重入。第二路 getUserMedia 会覆盖 stream/recorder，
    // 前一路麦克风的轨道就永远没人 stop，还会继续往新会话的计数里喂数据。
    if (state.value === 'preparing') return;
    // 正常录音中同上：重入等于把正在用的麦克风换掉。
    if (state.value === 'recording') return;
    // 收尾进行中（等尾片 + 排空队列 + finalize）：此时重入会把 finalize 掐掉，
    // 后端留下一条永远不结束的录音。让上一轮 stop() 走完再开新的。
    if (state.value === 'uploading') return;
    // 走到这里的失败态 / done 态：可能还留着一路活麦克风（分片失败时录音并未停），
    // 下面的 teardown 会把它拆干净再要新流。

    // 上一次尝试还没彻底收尾（录到一半失败、或 stop() 仍在排空队列）：
    // 先把它拆干净再开新的。拆的关键是停轨 + 让旧代次作废。
    if (active) {
      teardown(active);
      active = null;
    }
    clearTimers();

    const id = options.recordingId();
    if (!id) {
      failureReason.value = 'no-recording';
      state.value = 'failed';
      return;
    }

    // 先确认浏览器能力再要麦克风：不支持时不该弹出权限提示。
    if (typeof MediaRecorder === 'undefined' || !navigator.mediaDevices?.getUserMedia) {
      failureReason.value = 'unsupported';
      state.value = 'failed';
      return;
    }

    const take: Take = {
      gen: ++generation,
      id,
      stream: null,
      recorder: null,
      nextSeq: 0,
      queue: Promise.resolve(),
      pending: 0,
      uploaded: 0,
      started: false,
      startedAt: null,
      onStopped: null,
    };
    active = take;
    failureReason.value = null;
    releasedWhilePreparing = false;
    uploadedChunks.value = 0;
    pendingChunks.value = 0;
    elapsedMs.value = 0;
    state.value = 'preparing';

    const isCurrent = () => !disposed && active === take && generation === take.gen;

    try {
      take.stream = await navigator.mediaDevices.getUserMedia({
        audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true },
      });
    } catch {
      if (isCurrent()) {
        failureReason.value = 'permission';
        state.value = 'failed';
      }
      return;
    }

    // 权限提示期间用户已经点了停止：把刚打开的麦克风立刻关掉，
    // 不创建 recorder、不进入 recording —— 否则用户以为没录，实际麦克风是热的。
    if (!isCurrent() || releasedWhilePreparing) {
      releaseStream(take);
      if (active === take && !disposed) {
        active = null;
        state.value = 'idle';
      }
      return;
    }

    const activeRecorder = new MediaRecorder(take.stream);
    take.recorder = activeRecorder;
    take.started = true;
    activeRecorder.ondataavailable = (event: BlobEvent) => {
      if (event.data && event.data.size > 0) enqueue(take, event.data);
    };
    activeRecorder.onstart = () => {
      // 换代或已经拆掉了：不要再用旧 take 覆盖新 take 的状态。
      if (take !== active || disposed) return;
      const begin = Date.now();
      take.startedAt = begin;
      state.value = 'recording';
      tickTimer = setInterval(() => {
        elapsedMs.value = Date.now() - begin;
      }, ELAPSED_TICK_MS);
    };
    activeRecorder.onstop = () => {
      const frozen = take.startedAt;
      take.startedAt = null;
      take.recorder = null;
      if (take === active) {
        clearTimers();
        if (frozen !== null) elapsedMs.value = Date.now() - frozen;
      }
      releaseStream(take);
      const done = take.onStopped;
      take.onStopped = null;
      done?.();
    };
    // timeslice 交给浏览器自己切：ondataavailable 每 chunkMs 来一片。
    activeRecorder.start(chunkMs);
  };

  const stop = async () => {
    // 权限提示期间点停止：记下意图，start() 拿到流之后自行放弃。
    if (state.value === 'preparing') {
      releasedWhilePreparing = true;
      return;
    }
    const take = active;
    if (!take) return;
    // failed 也允许收尾：某一片上传失败时录音还在继续，用户点「结束」要能停掉
    // 麦克风并释放资源；后面的片照样上传（保留已录内容），但不 finalize。
    if (state.value !== 'recording' && state.value !== 'failed') return;
    // 麦克风都没开起来（permission/device 失败）时没有可收尾的东西，更不能
    // 对一条没有任何分片的录音调 finalize —— 后端会以 400 拒绝。
    if (!take.started) return;
    const gen = take.gen;
    const isCurrent = () => !disposed && active === take && generation === gen;
    // 先切到 uploading：录音已停，队列里可能还有片在飞。
    if (!failureReason.value) state.value = 'uploading';
    const pending = take.recorder;
    if (pending && pending.state !== 'inactive') {
      // 浏览器保证 onstop 之前把最后一片 emit 出来，所以等 onstop 完再排空队列
      // 就不会漏掉尾片。
      await new Promise<void>((resolve) => {
        take.onStopped = resolve;
        pending.stop();
      });
    } else {
      // 已经停了却没等到 onstop（设备被拔出等）：不再等回调，自己收尾。
      teardown(take);
    }
    // queue 内部已吞掉异常，这里只会等到排空。
    await drain(take);
    if (!isCurrent()) return;
    if (failureReason.value) {
      state.value = 'failed';
      return;
    }
    try {
      await finalize(take.id);
    } catch {
      if (isCurrent()) {
        failureReason.value = 'finalize';
        state.value = 'failed';
      }
      return;
    }
    if (!isCurrent()) return;
    state.value = 'done';
  };

  if (getCurrentInstance()) {
    onBeforeUnmount(() => {
      disposed = true;
      ++generation;
      if (active) {
        const take = active;
        active = null;
        teardown(take);
      }
      clearTimers();
    });
  }

  return { state, elapsedMs, uploadedChunks, pendingChunks, failureReason, start, stop };
}
