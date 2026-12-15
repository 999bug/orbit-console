import { CheckCircleTwoTone, SafetyCertificateOutlined, ThunderboltOutlined } from '@ant-design/icons';
import { Alert, App, Button, Checkbox, Descriptions, Form, Input, Modal, Select, Space, Tag, Typography } from 'antd';
import { useEffect, useState } from 'react';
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
  const [testing, setTesting] = useState(false);
  const [provisioning, setProvisioning] = useState(false);
  const [testResult, setTestResult] = useState<SSHTestResult>();
  const [fingerprint, setFingerprint] = useState('');
  const [fingerprintConfirmed, setFingerprintConfirmed] = useState(false);
  const [changesConfirmed, setChangesConfirmed] = useState(false);
  const [createdWorker, setCreatedWorker] = useState<Worker>();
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
    setFingerprintConfirmed(false);
    setChangesConfirmed(false);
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

  const testConnection = async () => {
    let values: WorkerDeployValues;
    try {
      values = await form.validateFields(selectedCredentialId
        ? ['address', 'port']
        : ['address', 'port', 'username', 'password', 'private_key']);
    } catch {
      return;
    }
    if (!ensureManualCredentials(values)) return;
    setTesting(true);
    resetVerification();
    try {
      const result = await api.testSSHConnection(connectionInput(values));
      setTestResult(result);
      setFingerprint(result.fingerprint ?? '');
      message.success('SSH 连接成功，请核对主机指纹后部署。');
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'SSH 测试失败');
    } finally {
      setTesting(false);
    }
  };

  const deploy = async () => {
    let values: WorkerDeployValues;
    try {
      values = await form.validateFields();
    } catch {
      return;
    }
    if (!fingerprint) {
      message.warning('请先完成 SSH 测试并确认指纹。');
      return;
    }
    if (!fingerprintConfirmed) {
      message.warning('请先核对并勾选确认主机指纹。');
      return;
    }
    if (!changesConfirmed) {
      message.warning('请先阅读并同意目标机配置变更。');
      return;
    }
    if (!ensureManualCredentials(values)) return;
    setProvisioning(true);
    try {
      let target = targetWorker;
      if (!target) {
        target = await api.createWorker({
          name: values.name.trim(),
          platform: values.platform,
          capabilities: ['kudu', 'hdfs', 'hive', 'hbase'],
        });
        setCreatedWorker(target);
      }
      const input: ProvisionInput = {
        ...connectionInput(values),
        fingerprint,
        sudo_password: selectedCredentialId ? '' : values.sudo_password ?? '',
        install_root: values.install_root.trim(),
        platform: values.platform,
        changes_confirmed: true,
      };
      const result = await api.provisionWorker(target.id, input);
      message.success('Worker 已安装、注册并上线。');
      onDeployed(result.worker);
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'Worker 部署失败');
    } finally {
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
        <Space wrap>
          <Button icon={<SafetyCertificateOutlined />} onClick={testConnection} loading={testing} disabled={provisioning}>测试连接并获取指纹</Button>
          <Button type="primary" icon={<ThunderboltOutlined />} onClick={deploy} loading={provisioning} disabled={!fingerprint || !fingerprintConfirmed || !changesConfirmed || testing}>
            {targetWorker ? '确认指纹并部署' : '确认指纹并添加部署'}
          </Button>
        </Space>
        <Alert
          className="section-gap"
          type="info"
          showIcon
          message="目标主机要求"
          description="需要 Linux、systemd、curl 和 Java 17 或 21（Java 24+ 不支持 Kudu 客户端）。安装器不会自动安装系统软件包；控制服务的 public-url 必须能从目标主机访问。"
        />
        {provisioning && (
          <Alert className="section-gap" type="info" showIcon message="正在安装 Worker 并等待注册" description={`控制服务会下载 ${platformLabel(platform)} 平台 JAR、配置 systemd 服务，并在 Worker 成功注册后返回结果。大型 JAR 首次下载可能需要数分钟。`} />
        )}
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
        {testResult && (
          <Checkbox checked={fingerprintConfirmed} onChange={(event) => setFingerprintConfirmed(event.target.checked)}>
            我已通过可信渠道核对上述主机指纹，确认部署到目标主机
          </Checkbox>
        )}
        <Alert
          className="section-gap"
          type="warning"
          showIcon
          message="部署 Worker 将修改目标机"
          description={
            <div>
              <div>创建 orbit-worker 系统用户和用户组，以及 /var/lib/orbit-console-worker 目录。</div>
              <div>安装 JAR 到 <Typography.Text code>{installRoot}/lib/hadoop-worker.jar</Typography.Text>，写入 Worker 环境文件和凭据状态文件。</div>
              <div>创建并启用 <Typography.Text code>orbit-console-worker@&lt;Worker ID&gt;.service</Typography.Text>，以 orbit-worker 非 root 账号运行。</div>
              <div>不会自动安装系统软件包，也不会修改 SSH 或防火墙配置。</div>
            </div>
          }
        />
        <Checkbox checked={changesConfirmed} onChange={(event) => setChangesConfirmed(event.target.checked)}>
          我已阅读并同意上述目标机配置变更
        </Checkbox>
      </Form>
    </Modal>
  );
}
