import { CheckCircleTwoTone, CopyOutlined, SafetyCertificateOutlined, ThunderboltOutlined } from '@ant-design/icons';
import { Alert, Button, Descriptions, Drawer, Form, Input, Select, Space, Tabs, Typography } from 'antd';
import { useCallback, useEffect, useState } from 'react';
import { api } from '@/lib/api';
import { copyText } from '@/lib/clipboard';
import { isWindowsPath } from '@/lib/format';
import { App } from 'antd';
import type { Host, InstallCommand, PermissionRepairInput, ProvisionInput, SSHCredential, SSHConnection, SSHTestResult } from '@/types';

interface SshInstallDrawerProps {
  host?: Host;
  onClose: () => void;
  onProvisioned?: () => void;
}

interface SSHFormValues extends SSHConnection {
  sudo_password: string;
  install_root: string;
}

function shellQuote(value: string): string {
  return "'" + value.replace(/'/g, "'\"'\"'") + "'";
}

function psQuote(value: string): string {
  return "'" + value.replace(/'/g, "''") + "'";
}

export function SshInstallDrawer(props: SshInstallDrawerProps) {
  if (!props.host) return null;
  return <SshInstallContent key={props.host.id} {...props} host={props.host} />;
}

function SshInstallContent({ host, onClose, onProvisioned }: Omit<SshInstallDrawerProps, 'host'> & { host: Host }) {
  const { message } = App.useApp();
  const [form] = Form.useForm<SSHFormValues>();
  const [serverUrl, setServerUrl] = useState(window.location.origin);
  const [busy, setBusy] = useState<'install' | 'repair' | null>(null);
  const [testResult, setTestResult] = useState<SSHTestResult>();
  const [fingerprint, setFingerprint] = useState('');
  const [actionError, setActionError] = useState<string>();
  const [installInfo, setInstallInfo] = useState<InstallCommand>();
  const [installLoading, setInstallLoading] = useState(false);
  const [installError, setInstallError] = useState<string>();
  const windowsHost = host.os === 'windows' || host.allowed_roots.some(isWindowsPath);
  const [activeTab, setActiveTab] = useState<'manual' | 'ssh'>(windowsHost ? 'manual' : 'ssh');
  const [manualOS, setManualOS] = useState<'linux' | 'windows'>(windowsHost ? 'windows' : 'linux');
  const [credentials, setCredentials] = useState<SSHCredential[]>([]);
  const [credentialsLoading, setCredentialsLoading] = useState(false);
  const [credentialsError, setCredentialsError] = useState<string>();
  const selectedCredentialValue = Form.useWatch('credential_id', form);
  const selectedCredentialId = typeof selectedCredentialValue === 'number' ? selectedCredentialValue : undefined;
  const installRoot = Form.useWatch('install_root', form) || '/opt/orbit-console';

  const resetVerification = () => {
    setTestResult(undefined);
    setFingerprint('');
    setActionError(undefined);
  };

  const loadInstallCommand = useCallback(async () => {
    setInstallLoading(true);
    setInstallError(undefined);
    try {
      const result = await api.installCommand(host.id, true);
      setInstallInfo(result);
      setServerUrl(result.server || window.location.origin);
    } catch (error) {
      setInstallError(error instanceof Error ? error.message : '注册令牌加载失败');
    } finally {
      setInstallLoading(false);
    }
  }, [host.id]);

  useEffect(() => {
    const controller = new AbortController();
    setCredentialsLoading(true);
    setCredentialsError(undefined);
    api.sshCredentials(controller.signal)
      .then(setCredentials)
      .catch((reason: unknown) => {
        if (!(reason instanceof DOMException && reason.name === 'AbortError')) setCredentialsError(reason instanceof Error ? reason.message : 'SSH 凭据加载失败');
      })
      .finally(() => {
        if (!controller.signal.aborted) setCredentialsLoading(false);
      });
    return () => controller.abort();
  }, []);

  const token = installInfo?.token ?? host.enrollment_token;
  const normalizedServer = serverUrl.replace(/\/$/, '');
  const allowedRootArgs = host.allowed_roots.map((root) => ` --allowed-root ${shellQuote(root)}`).join('');
  const installCommand = token
    ? `curl -fsSL ${shellQuote(`${normalizedServer}/install-agent.sh`)} | sudo bash -s -- --confirm-changes --server ${shellQuote(normalizedServer)} --token ${shellQuote(token)}${allowedRootArgs}`
    : '';
  const windowsRootArgs = host.allowed_roots.length ? ` -AllowedRoot @(${host.allowed_roots.map(psQuote).join(',')})` : '';
  const windowsCommand = token
    ? `powershell -NoProfile -ExecutionPolicy Bypass -Command "& ([scriptblock]::Create((Invoke-RestMethod -UseBasicParsing -Uri ${psQuote(`${normalizedServer}/install-agent.ps1`)}))) -ConfirmChanges -Server ${psQuote(normalizedServer)} -Token ${psQuote(token)}${windowsRootArgs}"`
    : '';

  const readConnection = async (): Promise<{ values: SSHFormValues; connection: SSHConnection } | undefined> => {
    let values: SSHFormValues;
    try {
      values = await form.validateFields();
    } catch {
      return undefined;
    }
    if (!selectedCredentialId && !values.password && !values.private_key?.trim()) {
      message.warning('请选择已保存凭据，或输入密码 / 私钥。');
      return undefined;
    }
    return {
      values,
      connection: {
        credential_id: selectedCredentialId,
        address: values.address.trim(),
        port: Number(values.port),
        username: selectedCredentialId ? '' : values.username?.trim() ?? '',
        password: selectedCredentialId ? '' : values.password ?? '',
        private_key: selectedCredentialId ? '' : values.private_key?.trim() ?? '',
        private_key_passphrase: selectedCredentialId ? '' : values.private_key_passphrase ?? '',
      },
    };
  };

  const runSSHTest = async (connection: SSHConnection): Promise<SSHTestResult> => {
    const result = await api.sshTest(host.id, connection);
    if (!result.fingerprint) throw new Error('SSH 测试未返回主机指纹');
    setTestResult(result);
    setFingerprint(result.fingerprint);
    return result;
  };

  const installAgent = async () => {
    setBusy('install');
    setActionError(undefined);
    try {
      const prepared = await readConnection();
      if (!prepared) return;
      const result = await runSSHTest(prepared.connection);
      const input: ProvisionInput = {
        ...prepared.connection,
        fingerprint: result.fingerprint,
        sudo_password: selectedCredentialId ? '' : prepared.values.sudo_password ?? '',
        install_root: prepared.values.install_root.trim(),
        changes_confirmed: true,
      };
      await api.provision(host.id, input);
      message.success('Agent 安装指令已下发，主机上线后会自动同步状态。');
      form.setFieldsValue({ password: '', private_key: '', sudo_password: '' });
      onProvisioned?.();
    } catch (error) {
      const text = error instanceof Error ? error.message : '一键安装失败';
      setActionError(text);
      message.error(text);
    } finally {
      setBusy(null);
    }
  };

  const repairPermissions = async () => {
    setBusy('repair');
    setActionError(undefined);
    try {
      const prepared = await readConnection();
      if (!prepared) return;
      const result = testResult && fingerprint ? testResult : await runSSHTest(prepared.connection);
      const input: PermissionRepairInput = {
        ...prepared.connection,
        fingerprint: result.fingerprint,
        sudo_password: selectedCredentialId ? '' : prepared.values.sudo_password ?? '',
        changes_confirmed: true,
      };
      await api.repairPermissions(host.id, input);
      message.success('目录权限已修复，可返回文件页刷新。');
      onProvisioned?.();
    } catch (error) {
      const text = error instanceof Error ? error.message : '目录权限修复失败';
      setActionError(text);
      message.error(text);
    } finally {
      setBusy(null);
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

  const connectionTab = (
    <Form
      form={form}
      layout="vertical"
      initialValues={{
        credential_id: 'manual',
        address: host.hostname ?? '',
        port: 22,
        username: 'root',
        password: '',
        private_key: '',
        private_key_passphrase: '',
        sudo_password: '',
        install_root: '/opt/orbit-console',
      }}
      onValuesChange={resetVerification}
      className="ssh-form"
    >
      <Form.Item name="credential_id" label="认证方式" extra="可直接填写密码或私钥，也可选择已保存凭据。">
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
      <div className="form-grid two-columns">
        <Form.Item name="address" label="SSH 地址" rules={[{ required: true, message: '请输入 IP 或域名' }]}>
          <Input placeholder="192.168.1.10" />
        </Form.Item>
        <Form.Item name="port" label="端口" rules={[{ required: true }]}>
          <Input type="number" min={1} max={65535} />
        </Form.Item>
        <Form.Item name="username" label="用户名" rules={[{ required: true, message: '请输入 SSH 用户名' }]}>
          <Input placeholder="root" disabled={Boolean(selectedCredentialId)} />
        </Form.Item>
        <Form.Item name="sudo_password" label="sudo 密码" extra={selectedCredentialId ? '使用凭据中保存的 sudo 密码' : '免密 sudo 可留空'}>
          <Input.Password placeholder="可选" autoComplete="new-password" disabled={Boolean(selectedCredentialId)} />
        </Form.Item>
        <Form.Item name="password" label="SSH 密码" extra={selectedCredentialId ? '使用凭据中加密保存的密码' : '与私钥二选一'}>
          <Input.Password placeholder="与私钥二选一" autoComplete="new-password" disabled={Boolean(selectedCredentialId)} />
        </Form.Item>
        <Form.Item name="install_root" label="安装目录" rules={[{ required: true, message: '请输入安装目录' }]}>
          <Input placeholder="/opt/orbit-console" />
        </Form.Item>
      </div>
      <Form.Item name="private_key" label="SSH 私钥" extra="粘贴 PEM 格式私钥；使用私钥时无需填写密码。">
        <Input.TextArea rows={3} placeholder="-----BEGIN OPENSSH PRIVATE KEY-----" className="mono" disabled={Boolean(selectedCredentialId)} />
      </Form.Item>
      <Form.Item name="private_key_passphrase" label="私钥口令">
        <Input.Password placeholder="私钥已加密时填写" autoComplete="new-password" disabled={Boolean(selectedCredentialId)} />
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
              ...Object.entries(testResult).filter(([key]) => key !== 'fingerprint').map(([key, value]) => ({
                key,
                label: key,
                children: typeof value === 'string' ? value : JSON.stringify(value),
              })),
            ]} />
          }
        />
      )}
      {actionError && <Alert className="section-gap" type="error" showIcon message="操作未完成" description={actionError} />}
      <Alert
        className="section-gap"
        type="warning"
        showIcon
        message="安装 Agent 将修改目标机"
        description={
          <div>
            <div>创建 <Typography.Text code>orbit-console</Typography.Text> 系统用户；为允许目录 <Typography.Text code>{host.allowed_roots.join('、')}</Typography.Text> 配置 ACL（缺少 <Typography.Text code>setfacl</Typography.Text> 时自动安装 acl 包）。</div>
            <div>安装 Agent 到 <Typography.Text code>{installRoot}/bin/orbit-console-agent</Typography.Text> 并启用 <Typography.Text code>orbit-console-agent</Typography.Text> systemd 服务。</div>
          </div>
        }
      />
      <Space wrap>
        <Button type="primary" icon={<ThunderboltOutlined />} onClick={() => void installAgent()} loading={busy === 'install'} disabled={busy === 'repair'}>
          {host.agent_enrolled ? '测试连接并重新安装 Agent' : '测试连接并安装 Agent'}
        </Button>
        <Button icon={<SafetyCertificateOutlined />} onClick={() => void repairPermissions()} loading={busy === 'repair'} disabled={busy === 'install'}>
          仅修复目录权限
        </Button>
      </Space>
      <Typography.Paragraph type="secondary" className="form-tip">
        点击安装即确认使用测试返回的主机指纹并同意上述目标机变更；仅修复目录权限只更新允许目录 ACL，不重装 Agent。
      </Typography.Paragraph>
    </Form>
  );

  const manualTab = (
    <Space direction="vertical" size="large" className="full-width">
      <Alert
        type="warning"
        showIcon
        message="手动安装也会修改目标机"
        description={manualOS === 'windows' ? (
          <div>
            <div>安装目录为 <Typography.Text code>%ProgramData%\orbit-console-agent</Typography.Text>，并注册计划任务 <Typography.Text code>OrbitConsoleAgent</Typography.Text>，以 SYSTEM 身份开机启动。</div>
            <div>Agent 以 SYSTEM 运行，无需修改目录 ACL。允许目录：<Typography.Text code>{host.allowed_roots.join('、')}</Typography.Text></div>
            <div>仅支持 Windows 10 及以上，需要在管理员 PowerShell 中执行。</div>
          </div>
        ) : (
          <div>
            <div>命令会创建 orbit-console 系统用户和目录，对允许目录递归添加 ACL（缺少 setfacl 时自动安装 acl 包），并安装、启用 systemd 服务。</div>
            <div>允许目录：<Typography.Text code>{host.allowed_roots.join('、')}</Typography.Text></div>
            <div>默认安装目录：<Typography.Text code>/usr/local/bin/orbit-console-agent</Typography.Text></div>
          </div>
        )}
      />
      {!installInfo ? (
        installLoading ? (
          <Alert type="info" showIcon message="正在生成安装命令与一次性注册令牌…" />
        ) : installError ? (
          <Alert type="error" showIcon message="注册令牌加载失败" description={installError} action={<Button onClick={() => void loadInstallCommand()}>重试</Button>} />
        ) : (
          <Space direction="vertical" size="small">
            <Button type="primary" icon={<ThunderboltOutlined />} loading={installLoading} onClick={() => void loadInstallCommand()}>
              生成安装命令与令牌
            </Button>
            <Typography.Text type="secondary" className="tiny-text">生成后即可复制命令到目标主机执行；每次刷新令牌旧令牌会失效。</Typography.Text>
          </Space>
        )
      ) : !token ? (
        <Alert type="warning" showIcon message="注册令牌不可用" description="请重试生成令牌，或使用 SSH 一键安装。" />
      ) : (
        <>
          <Alert type="warning" showIcon message="请妥善保存注册令牌" description="该令牌用于 Agent 注册，具有一次性使用限制，请勿在公开渠道传播。" />
          <div>
            <Typography.Text strong>Enrollment token</Typography.Text>
            <Input.TextArea className="mono section-gap-small" value={token} readOnly autoSize={{ minRows: 2, maxRows: 4 }} />
            <Button icon={<CopyOutlined />} onClick={() => void copyText(token).then(() => message.success('令牌已复制')).catch((reason: Error) => message.error(reason.message))}>复制令牌</Button>
          </div>
          <Form layout="vertical">
            <Form.Item label="控制服务地址" extra="请填写目标主机可以访问的地址，默认使用当前页面地址。">
              <Input
                value={serverUrl}
                onChange={(event) => setServerUrl(event.target.value)}
                placeholder="https://control.example.com"
              />
            </Form.Item>
          </Form>
          <Tabs
            size="small"
            activeKey={manualOS}
            onChange={(key) => setManualOS(key === 'windows' ? 'windows' : 'linux')}
            items={[
              {
                key: 'linux',
                label: 'Linux / sudo',
                children: (
                  <div>
                    <Input.TextArea className="mono command-box section-gap-small" value={installCommand} readOnly autoSize={{ minRows: 3, maxRows: 6 }} />
                    <Space>
                      <Button icon={<CopyOutlined />} onClick={() => void copyText(installCommand).then(() => message.success('安装命令已复制')).catch((reason: Error) => message.error(reason.message))}>复制命令</Button>
                      <Button loading={installLoading} onClick={() => void loadInstallCommand()}>刷新令牌</Button>
                    </Space>
                    <Typography.Paragraph type="secondary" className="form-tip">
                      默认从控制服务的 /install-agent.sh 获取安装脚本，并通过一次性 enrollment_token 注册。部署路径不同时，请按实际安装入口调整命令。
                    </Typography.Paragraph>
                  </div>
                ),
              },
              {
                key: 'windows',
                label: 'Windows 10+ / 管理员 PowerShell',
                children: (
                  <div>
                    <Input.TextArea className="mono command-box section-gap-small" value={windowsCommand} readOnly autoSize={{ minRows: 4, maxRows: 8 }} />
                    <Space>
                      <Button icon={<CopyOutlined />} onClick={() => void copyText(windowsCommand).then(() => message.success('安装命令已复制')).catch((reason: Error) => message.error(reason.message))}>复制命令</Button>
                    </Space>
                    <Typography.Paragraph type="secondary" className="form-tip">
                      在管理员 PowerShell 中执行。脚本从控制服务的 /install-agent.ps1 下载安装器，校验系统版本与允许目录后注册计划任务 OrbitConsoleAgent；日志写入 %ProgramData%\orbit-console-agent\agent.log。
                    </Typography.Paragraph>
                  </div>
                ),
              },
            ]}
          />
        </>
      )}
    </Space>
  );

  return (
    <Drawer
      title={`注册与安装 · ${host.name}`}
      open={Boolean(host)}
      onClose={onClose}
      width="min(760px, 95vw)"
    >
      <Tabs
        activeKey={activeTab}
        onChange={(key) => setActiveTab(key === 'manual' ? 'manual' : 'ssh')}
        items={windowsHost ? [
          { key: 'manual', label: '手动安装', children: manualTab, forceRender: true },
        ] : [
          { key: 'ssh', label: 'SSH 一键安装', children: connectionTab, forceRender: true },
          { key: 'manual', label: '手动安装', children: manualTab, forceRender: true },
        ]}
      />
    </Drawer>
  );
}
