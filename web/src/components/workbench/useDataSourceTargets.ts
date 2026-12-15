import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { ApiError, api, runJob } from '@/lib/api';
import type { JobRunOptions } from '@/lib/api';
import { workerSupports } from '@/lib/datasource';
import type { Cluster, ClusterType, Job, Worker } from '@/types';

function savedNumber(key: string): number | undefined {
  try {
    const value = Number(localStorage.getItem(key));
    return Number.isInteger(value) && value > 0 ? value : undefined;
  } catch {
    return undefined;
  }
}

function saveNumber(key: string, value?: number): void {
  try {
    if (value === undefined) localStorage.removeItem(key);
    else localStorage.setItem(key, String(value));
  } catch {
    // Selection persistence is optional.
  }
}

function isAbort(reason: unknown): boolean {
  return reason instanceof DOMException && reason.name === 'AbortError';
}

export function useDataSourceTargets(type: ClusterType) {
  const [clusters, setClusters] = useState<Cluster[]>([]);
  const [workers, setWorkers] = useState<Worker[]>([]);
  const [metadataLoading, setMetadataLoading] = useState(true);
  const [metadataError, setMetadataError] = useState<string>();
  const [clusterId, setClusterIdState] = useState<number | undefined>(() => savedNumber(`orbit.datasource.${type}.cluster`));
  const [workerId, setWorkerIdState] = useState<number | undefined>(() => savedNumber(`orbit.datasource.${type}.worker`));
  const [busyOperation, setBusyOperation] = useState<string>();
  const [activeJob, setActiveJob] = useState<Job>();
  const metadataController = useRef<AbortController>();
  const operationController = useRef<AbortController>();
  const operationSequence = useRef(0);

  const enabledClusters = useMemo(
    () => clusters.filter((cluster) => cluster.type === type && cluster.enabled),
    [clusters, type],
  );
  const selectedCluster = useMemo(
    () => enabledClusters.find((cluster) => cluster.id === clusterId),
    [enabledClusters, clusterId],
  );
  const clusterPlatform = selectedCluster?.config?.platform ? String(selectedCluster.config.platform) : undefined;
  const compatibleWorkers = useMemo(
    () => workers.filter((worker) => workerSupports(worker, type, clusterPlatform)),
    [workers, type, clusterPlatform],
  );
  const selectedWorker = useMemo(
    () => compatibleWorkers.find((worker) => worker.id === workerId),
    [compatibleWorkers, workerId],
  );
  const metadataReady = !metadataLoading && !metadataError;
  const canOperate = metadataReady && clusterId !== undefined && workerId !== undefined;

  const loadMetadata = useCallback(async () => {
    metadataController.current?.abort();
    const controller = new AbortController();
    metadataController.current = controller;
    setMetadataLoading(true);
    setMetadataError(undefined);
    try {
      const [clusterData, workerData] = await Promise.all([
        api.clusters(type, controller.signal),
        api.workers(controller.signal),
      ]);
      if (controller.signal.aborted) return;
      setClusters(clusterData);
      setWorkers(workerData);
      const enabled = clusterData.filter((cluster) => cluster.type === type && cluster.enabled);
      setClusterIdState((current) => enabled.some((cluster) => cluster.id === current) ? current : enabled[0]?.id);
      const initialCluster = enabled.find((cluster) => cluster.id === clusterId) ?? enabled[0];
      const platform = initialCluster?.config?.platform ? String(initialCluster.config.platform) : undefined;
      const online = workerData.filter((worker) => workerSupports(worker, type, platform));
      setWorkerIdState((current) => online.some((worker) => worker.id === current) ? current : online[0]?.id);
    } catch (reason) {
      if (!isAbort(reason)) setMetadataError(reason instanceof Error ? reason.message : '集群或 Worker 加载失败');
    } finally {
      if (!controller.signal.aborted) setMetadataLoading(false);
    }
  }, [clusterId, type]);

  useEffect(() => {
    void loadMetadata();
    return () => metadataController.current?.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [type]);

  useEffect(() => saveNumber(`orbit.datasource.${type}.cluster`, clusterId), [clusterId, type]);
  useEffect(() => saveNumber(`orbit.datasource.${type}.worker`, workerId), [workerId, type]);
  useEffect(() => () => operationController.current?.abort(), []);

  const setClusterId = useCallback((value?: number) => {
    operationController.current?.abort();
    operationController.current = undefined;
    setBusyOperation(undefined);
    setClusterIdState(value);
    const nextCluster = clusters.find((cluster) => cluster.id === value);
    const platform = nextCluster?.config?.platform ? String(nextCluster.config.platform) : undefined;
    const online = workers.filter((worker) => workerSupports(worker, type, platform));
    setWorkerIdState((current) => (online.some((worker) => worker.id === current) ? current : online[0]?.id));
  }, [clusters, type, workers]);

  const setWorkerId = useCallback((value?: number) => {
    operationController.current?.abort();
    operationController.current = undefined;
    setBusyOperation(undefined);
    setWorkerIdState(value);
  }, []);

  const run = useCallback(async <T,>(
    targetClusterId: number,
    label: string,
    operation: string,
    payload: unknown,
    options: Pick<JobRunOptions, 'idempotencyKey' | 'onUpdate' | 'pollIntervalMs' | 'timeoutMs'> = {},
  ): Promise<T> => {
    if (!metadataReady) throw new Error('集群和 Worker 信息尚未加载完成');
    if (workerId === undefined) throw new Error('请先选择在线 Worker');
    if (operationController.current) throw new Error('已有任务正在执行，请等待完成');
    const controller = new AbortController();
    const sequence = ++operationSequence.current;
    operationController.current = controller;
    setBusyOperation(label);
    setActiveJob(undefined);
    try {
      return await runJob<T>(workerId, { cluster_id: targetClusterId, operation, payload }, {
        ...options,
        signal: controller.signal,
        onUpdate: (job) => {
          setActiveJob(job);
          options.onUpdate?.(job);
        },
      });
    } finally {
      if (operationSequence.current === sequence && operationController.current === controller) {
        operationController.current = undefined;
        setBusyOperation(undefined);
      }
    }
  }, [metadataReady, workerId]);

  const cancelWait = useCallback(() => {
    operationController.current?.abort();
    operationController.current = undefined;
    setBusyOperation(undefined);
  }, []);

  const timeoutJob = (reason: unknown): Job | undefined => {
    if (reason instanceof ApiError && reason.payload && typeof reason.payload === 'object') {
      const candidate = reason.payload as Partial<Job>;
      if (typeof candidate.id === 'string' && typeof candidate.status === 'string') return candidate as Job;
    }
    return undefined;
  };

  return {
    type,
    clusters: enabledClusters,
    workers: compatibleWorkers,
    allWorkers: workers,
    selectedCluster,
    selectedWorker,
    clusterId,
    workerId,
    setClusterId,
    setWorkerId,
    metadataLoading,
    metadataError,
    metadataReady,
    canOperate,
    busyOperation,
    activeJob,
    loadMetadata,
    run,
    cancelWait,
    timeoutJob,
  };
}
