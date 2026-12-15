import { CheckCircleTwoTone, ThunderboltOutlined } from '@ant-design/icons';
import { Alert, App, Button, Descriptions, Form, Input, Modal, Progress, Select, Space, Tag, Typography } from 'antd';
import { useEffect, useRef, useState } from 'react';
import { api } from '@/lib/api';
import { PLATFORM_OPTIONS, platformLabel } from '@/lib/datasource';
import type { ProvisionInput, SSHCredential, SSHConnection, SSHTestResult, Worker } from '@/types';

interface WorkerDeployModalProps {
  worker?: Worker;
  onClose: () => void;
  onDeployed: (worker: Worker) => void;
}

interface WorkerDeployValues extends SSHConnection {
  name: string;
  platform: string;
  sudo_password: string;
  install_root: string;
}

export function WorkerDeployModal({ worker, onClose, onDeployed }: WorkerDeployModalProps) {
  const { message } = App.useApp();
  const [form] = Form.useForm<WorkerDeployValues>();
  const [credentials, setCredentials] = useState<SSHCredential[]>([]);
  const [credentialsLoading, setCredentialsLoading] = useState(false);
  const [credentialsError, setCredentialsError] = useState<string>();
  const [provisioning, setProvisioning] = useState(false);
  const [testResult, setTestResult] = useState<SSHTestResult>();
  const [fingerprint, setFingerprint] = useState('');
  const [actionError, setActionError] = useState<string>();
  const [createdWorker, setCreatedWorker] = useState<Worker>();
  const [liveWorker, setLiveWorker] = useState<Worker>();
  const [deployStage, setDeployStage] = useState<string>();
  const progressRef = useRef<HTMLDivElement>(null);
  const selectedCredentialValue = Form.useWatch('credential_id', form);
  const selectedCredentialId = typeof selectedCredentialValue === 'number' ? selectedCredentialValue : undefined;
  const targetWorker = worker ?? createdWorker;
  const installRoot = Form.useWatch('install_root', form) || '/opt/orbit-console';
  const platform = Form.useWatch('platform', form) || worker?.platform || 'apache';

  useEffect(() => {
    const controller = new AbortController();
    setCredentialsLoading(true);
    setCredentialsError(undefined);
    api.sshCredentials(controller.signal)
      .then(setCredentials)
      .catch((reason: unknown) => {
        if (!(reason instanceof DOMException && reason.name === 'AbortError')) {
          setCredentialsError(reason instanceof Error ? reason.message : 'SSH 凭据加载失败');
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) setCredentialsLoading(false);
      });
    return () => controller.abort();
  }, []);

  const resetVerification = () => {
    setTestResult(undefined);
    setFingerprint('');
    setActionError(undefined);
    setLiveWorker(undefined);
    setDeployStage(undefined);
  };

  const connectionInput = (values: WorkerDeployValues): SSHConnection => ({
    credential_id: selectedCredentialId,
    address: values.address.trim(),
    port: Number(values.port),
    username: selectedCredentialId ? '' : values.username?.trim() ?? '',
    password: selectedCredentialId ? '' : values.password ?? '',
    private_key: selectedCredentialId ? '' : values.private_key?.trim() ?? '',
    private_key_passphrase: selectedCredentialId ? '' : values.private_key_passphrase ?? '',
  });

  const ensureManualCredentials = (values: WorkerDeployValues): boolean => {
    if (!selectedCredentialId && !values.password && !values.private_key?.trim()) {
      message.warning('请选择已保存凭据，或输入密码 / 私钥。');
      return false;
    }
    return true;
  };

  const deploy = async () => {
    let values: WorkerDeployValues;
    try {
      values = await form.validateFields();
    } catch {
      return;
    }
    if (!ensureManualCredentials(values)) return;
    setProvisioning(true);
    setActionError(undefined);
    setLiveWorker(undefined);
    setDeployStage('正在测试 SSH 连接…');
    let target = targetWorker;
    let pollTimer: number | undefined;
    try {
      const connection = connectionInput(values);
      const tested = await api.testSSHConnection(connection);
      setTestResult(tested);
      const nextFingerprint = tested.fingerprint ?? '';
      setFingerprint(nextFingerprint);
      if (!nextFingerprint) throw new Error('SSH 测试未返回主机指纹');
      if (!target) {
        setDeployStage('正在创建 Worker 记录…');
        target = await api.createWorker({
          name: values.name.trim(),
          platform: values.platform,
          capabilities: ['kudu', 'hdfs', 'hive', 'hbase'],
        });
        setCreatedWorker(target);
      }
      setLiveWorker(target);
      setDeployStage('已提交部署，等待服务器返回进度…');
      const targetID = target.id;
      pollTimer = window.setInterval(() => {
        api.worker(targetID).then((current) => setLiveWorker(current)).catch(() => undefined);
      }, 800);
      const input: ProvisionInput = {
        ...connection,
        fingerprint: nextFingerprint,
        sudo_password: selectedCredentialId ? '' : values.sudo_password ?? '',
        install_root: values.install_root.trim(),
        platform: values.platform,
        changes_confirmed: true,
      };
      const result = await api.provisionWorker(target.id, input);
      setLiveWorker(result.worker);
      message.success('Worker 已安装、注册并上线。');
      onDeployed(result.worker);
    } catch (error) {
      const text = error instanceof Error ? error.message : 'Worker 部署失败';
      setActionError(text);
      message.error(text);
      if (target) {
        try {
          setLiveWorker(await api.worker(target.id));
        } catch {
          // Keep the last known progress when the follow-up read fails.
        }
      }
    } finally {
      if (pollTimer !== undefined) window.clearInterval(pollTimer);
      setProvisioning(false);
    }
  };

  const selectCredential = (value: number | 'manual') => {
    resetVerification();
    if (value === 'manual') return;
    const credential = credentials.find((item) => item.id === value);
    form.setFieldsValue({
      credential_id: value,
      port: credential?.port ?? 22,
      username: credential?.username ?? '',
      password: '',
      sudo_password: '',
      private_key: '',
      private_key_passphrase: '',
    });
  };

  const requestClose = () => {
    if (!provisioning) onClose();
  };

  const progressPercent = Math.max(0, Math.min(100, liveWorker?.install_progress ?? 0));
  const installFailed = liveWorker?.install_state === 'failed';
  const progressMessage = liveWorker?.install_message || (installFailed ? actionError : deployStage) || `正在部署 ${platformLabel(platform)} Worker…`;
  const showProgress = provisioning || liveWorker?.install_state === 'installing' || installFailed;

  useEffect(() => {
    if (showProgress) progressRef.current?.scrollIntoView({ block: 'nearest' });
  }, [showProgress]);

  return (
    <Modal
      title={worker ? `部署 / 重新部署 · ${worker.name}` : '添加并部署 Worker'}
      open
      onCancel={requestClose}
      closable={!provisioning}
      maskClosable={!provisioning}
      keyboard={!provisioning}
      footer={null}
      width="min(760px, 95vw)"
      destroyOnHidden
    >
      <Form
        form={form}
        layout="vertical"
        initialValues={{
          name: worker?.name ?? '',
          platform: worker?.platform || 'apache',
          credential_id: 'manual',
          address: worker?.hostname ?? '',
          port: 22,
          username: 'root',
          password: '',
          private_key: '',
          private_key_passphrase: '',
          sudo_password: '',
          install_root: '/opt/orbit-console',
        }}
      >
        <div className="form-grid two-columns">
          <Form.Item name="name" label="Worker 名称" rules={[{ required: true, message: '请输入 Worker 名称' }, { max: 100 }]}>
            <Input placeholder="kudu-worker-01" disabled={Boolean(targetWorker)} />
          </Form.Item>
          <Form.Item name="platform" label="平台 JAR" rules={[{ required: true, message: '请选择平台' }]}
            extra="控制面会下发对应平台的 Worker JAR；部署后 Worker 以该平台注册。">
            <Select options={PLATFORM_OPTIONS.map((item) => ({ value: item.value, label: item.label }))} />
          </Form.Item>
          <Form.Item label="能力">
            <Space size={[4, 4]} wrap>
              {['kudu', 'hdfs', 'hive', 'hbase'].map((capability) => <Tag key={capability} color="blue">{capability}</Tag>)}
            </Space>
            <Typography.Text type="secondary" className="section-gap-small">HDFS / Hive / HBase 操作要求集群平台与 Worker 平台一致。</Typography.Text>
          </Form.Item>
        </div>
        <Form.Item name="credential_id" label="认证方式" extra="选择已保存凭据时无需再次输入密码，也可切换为手动输入。">
          <Select
            loading={credentialsLoading}
            onChange={selectCredential}
            options={[
              { value: 'manual', label: '手动输入密码或私钥' },
              ...credentials.map((credential) => ({ value: credential.id, label: `${credential.name} · ${credential.username}@:${credential.port}` })),
            ]}
          />
        </Form.Item>
        {credentialsError && <Alert className="section-gap-small" type="warning" showIcon message="已保存凭据加载失败" description={credentialsError} />}
        {createdWorker && !worker && (
          <Alert className="section-gap-small" type="warning" showIcon message="Worker 记录已创建" description={`记录 ID 为 ${createdWorker.id}。若部署失败，可直接重试，不会重复创建记录。`} />
        )}
        <div className="form-grid two-columns">
          <Form.Item name="address" label="SSH 地址" rules={[{ required: true, message: '请输入 IP 或域名' }]}>
            <Input placeholder="192.168.1.10" onChange={resetVerification} />
          </Form.Item>
          <Form.Item name="port" label="端口" rules={[{ required: true }]}>
            <Input type="number" min={1} max={65535} onChange={resetVerification} />
          </Form.Item>
          <Form.Item name="username" label="用户名" rules={[{ required: true, message: '请输入 SSH 用户名' }]}>
            <Input placeholder="root" disabled={Boolean(selectedCredentialId)} onChange={resetVerification} />
          </Form.Item>
          <Form.Item name="sudo_password" label="sudo 密码" extra={selectedCredentialId ? '使用凭据中保存的 sudo 密码' : '免密 sudo 可留空'}>
            <Input.Password placeholder="可选" autoComplete="new-password" disabled={Boolean(selectedCredentialId)} onChange={resetVerification} />
          </Form.Item>
          <Form.Item name="password" label="SSH 密码" extra={selectedCredentialId ? '使用凭据中加密保存的密码' : '与私钥二选一'}>
            <Input.Password placeholder="与私钥二选一" autoComplete="new-password" disabled={Boolean(selectedCredentialId)} onChange={resetVerification} />
          </Form.Item>
          <Form.Item name="install_root" label="安装目录" rules={[{ required: true, message: '请输入安装目录' }]}>
            <Input placeholder="/opt/orbit-console" onChange={resetVerification} />
          </Form.Item>
        </div>
        <Form.Item name="private_key" label="SSH 私钥" extra="粘贴 PEM 格式私钥；使用私钥时无需填写密码。">
          <Input.TextArea rows={4} placeholder="-----BEGIN OPENSSH PRIVATE KEY-----" className="mono" disabled={Boolean(selectedCredentialId)} onChange={resetVerification} />
        </Form.Item>
        <Form.Item name="private_key_passphrase" label="私钥口令">
          <Input.Password placeholder="私钥已加密时填写" autoComplete="new-password" disabled={Boolean(selectedCredentialId)} onChange={resetVerification} />
        </Form.Item>
        {testResult && (
          <Alert
            className="section-gap"
            type="success"
            showIcon
            icon={<CheckCircleTwoTone />}
            message="SSH 连接已验证"
            description={
              <Descriptions size="small" column={1} items={[
                { key: 'fingerprint', label: '主机指纹', children: <Typography.Text copyable className="mono">{fingerprint}</Typography.Text> },
                { key: 'os', label: '系统', children: String(testResult.os ?? '—') },
                { key: 'arch', label: '架构', children: String(testResult.arch ?? '—') },
                { key: 'hostname', label: '主机名', children: String(testResult.hostname ?? '—') },
              ]} />
            }
          />
        )}
        {actionError && <Alert className="section-gap" type="error" showIcon message="部署未完成" description={actionError} />}
        <Alert
          className="section-gap"
          type="warning"
          showIcon
          message="部署 Worker 将修改目标机"
          description={
            <div>
              <div>需要 Linux、systemd、curl 和 Java 17 或 21（Java 24+ 不支持 Kudu 客户端）；安装器不会自动安装系统软件包。</div>
              <div>创建 orbit-worker 系统用户、安装 JAR 到 <Typography.Text code>{installRoot}/lib/hadoop-worker.jar</Typography.Text>，并启用 <Typography.Text code>orbit-console-worker@&lt;Worker ID&gt;.service</Typography.Text>。</div>
              <div>不会修改 SSH 或防火墙配置；控制服务的 public-url 必须能从目标主机访问。</div>
            </div>
          }
        />
        <Space wrap className="section-gap">
          <Button type="primary" icon={<ThunderboltOutlined />} onClick={() => void deploy()} loading={provisioning}>
            {targetWorker ? '测试连接并重新部署' : '测试连接并部署 Worker'}
          </Button>
        </Space>
        <Typography.Paragraph type="secondary" className="form-tip">
          点击即确认使用测试返回的主机指纹并同意上述目标机变更。
        </Typography.Paragraph>
        {showProgress && (
          <div ref={progressRef}>
            <Alert
              className="section-gap"
              type={installFailed ? 'error' : 'info'}
              showIcon
              message={installFailed ? 'Worker 部署未完成' : `正在部署 ${platformLabel(platform)} Worker`}
              description={
                <Space direction="vertical" size={6} className="full-width">
                  <Progress percent={progressPercent} status={installFailed ? 'exception' : 'active'} />
                  <Typography.Text className="worker-install-message">{progressMessage}</Typography.Text>
                  <Typography.Text type="secondary" className="tiny-text">
                    步骤：准备 Worker JAR → SSH 连接并执行安装脚本 → 等待 Worker 注册 → 上线
                  </Typography.Text>
                </Space>
              }
            />
          </div>
        )}
      </Form>
    </Modal>
  );
}
