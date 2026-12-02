import { useEffect, useRef, useState } from "react";
import {
  errorMessage,
  request,
  transactionQuery,
  type Transaction,
  type TransactionPage,
} from "./api";

export function useApi<T>(path: string | null, revision = 0) {
  const key = `${path}:${revision}`;
  const [state, set] = useState<{
    key: string;
    data: T | null;
    error: string | null;
    loading: boolean;
  }>({ key, data: null, error: null, loading: !!path });
  useEffect(() => {
    const controller = new AbortController();
    set({ key, data: null, error: null, loading: !!path });
    if (path)
      request<T>(path, { signal: controller.signal })
        .then((data) => {
          if (!controller.signal.aborted)
            set({ key, data, error: null, loading: false });
        })
        .catch((error) => {
          if (!controller.signal.aborted)
            set({
              key,
              data: null,
              error: errorMessage(error),
              loading: false,
            });
        });
    return () => controller.abort();
  }, [path, key]);
  return state.key === key
    ? state
    : { data: null, error: null, loading: !!path };
}

export function useTransactions(
  account: string,
  from: string,
  to: string,
  status: string,
  revision: number,
) {
  const [state, set] = useState<{
    key: string;
    items: Transaction[];
    cursor: string | null;
    hasMore: boolean;
    loading: boolean;
    error: string | null;
  }>({
    key: "",
    items: [],
    cursor: null,
    hasMore: false,
    loading: false,
    error: null,
  });
  const key = JSON.stringify([account, from, to, status, revision]);
  const active = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    active.current = controller;
    set({
      key,
      items: [],
      cursor: null,
      hasMore: false,
      loading: !!account,
      error: null,
    });
    if (account)
      request<TransactionPage>(transactionQuery(account, from, to, status), {
        signal: controller.signal,
      })
        .then((page) => {
          if (!controller.signal.aborted)
            set({
              key,
              items: page.items,
              cursor: page.next_cursor,
              hasMore: page.has_more,
              loading: false,
              error: null,
            });
        })
        .catch((error) => {
          if (!controller.signal.aborted)
            set({
              key,
              items: [],
              cursor: null,
              hasMore: false,
              loading: false,
              error: errorMessage(error),
            });
        });
    return () => controller.abort();
  }, [account, from, to, status, key]);
  async function more() {
    const controller = active.current;
    if (
      !controller ||
      controller.signal.aborted ||
      state.loading ||
      !state.cursor ||
      state.key !== key
    )
      return;
    set((s) => ({ ...s, loading: true, error: null }));
    try {
      const page = await request<TransactionPage>(
        transactionQuery(account, from, to, status, state.cursor),
        { signal: controller.signal },
      );
      if (!controller.signal.aborted)
        set((s) => ({
          ...s,
          items: [
            ...s.items,
            ...page.items.filter(
              (item) => !s.items.some((old) => old.id === item.id),
            ),
          ],
          cursor: page.next_cursor,
          hasMore: page.has_more,
          loading: false,
        }));
    } catch (error) {
      if (!controller.signal.aborted)
        set((s) => ({ ...s, loading: false, error: errorMessage(error) }));
    }
  }
  return {
    ...(state.key === key
      ? state
      : {
          items: [],
          loading: !!account,
          error: null,
          hasMore: false,
          cursor: null,
        }),
    more,
  };
}
