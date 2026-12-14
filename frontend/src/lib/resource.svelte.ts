import { api } from './catalog';
// Keep state local to the mounted page and cancel superseded requests.
export function resource<T>(path: () => string, delay = 0) {
  let data = $state<T>(),
    error = $state(''),
    loading = $state(false),
    revision = $state(0);
  $effect(() => {
    const url = path();
    revision;
    const controller = new AbortController();
    error = '';
    loading = !!url;
    if (!url) {
      data = undefined;
      return;
    }
    const timer = setTimeout(async () => {
      try {
        const next = await api<T>(url, { signal: controller.signal });
        if (!controller.signal.aborted) data = next;
      } catch (e) {
        if (!controller.signal.aborted) {
          data = undefined;
          error = (e as Error).message;
        }
      } finally {
        if (!controller.signal.aborted) loading = false;
      }
    }, delay);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  });
  return {
    get data() {
      return data;
    },
    get error() {
      return error;
    },
    get loading() {
      return loading;
    },
    retry() {
      revision++;
    },
  };
}
