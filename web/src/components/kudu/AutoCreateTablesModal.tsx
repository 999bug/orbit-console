import { Alert, App, Button, Form, Input, InputNumber, Modal, Typography } from 'antd';
import { useState } from 'react';
import type { KuduAutoCreateRequest } from '@/types';

interface AutoCreateFormValue {
  database?: string;
  prefix?: string;
  count?: number | null;
  rows?: number | null;
}

interface AutoCreateTablesModalProps {
  open: boolean;
  onClose: () => void;
  onSubmit: (request: KuduAutoCreateRequest) => Promise<void>;
}

function AutoCreateForm({ onClose, onSubmit }: Omit<AutoCreateTablesModalProps, 'open'>) {
  const [form] = Form.useForm<AutoCreateFormValue>();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  const { message } = App.useApp();

  const submit = async (values: AutoCreateFormValue) => {
    setError(undefined);
    const request: KuduAutoCreateRequest = {};
    const database = values.database?.trim();
    const prefix = values.prefix?.trim();
    if (database) request.database = database;
    if (prefix) request.prefix = prefix;
    if (values.count !== null && values.count !== undefined) request.count = values.count;
    if (values.rows !== null && values.rows !== undefined) request.rows = values.rows;
    setSaving(true);
    try {
      await onSubmit(request);
      form.resetFields();
    } catch (reason) {
      const text = reason instanceof Error ? reason.message : '自动建表失败';
      setError(text);
      message.error(text);
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      <Alert
        type="info"
        showIcon
        message="自动创建测试表并填充测试数据"
        description="所有设置均可留空：默认在 default 库创建 1 张表，每表写入 5 行测试数据，表名自动使用 orbit_auto_ 前缀加时间戳。"
      />
      {error && <Alert className="section-gap-small" type="error" showIcon message={error} />}
      <Form<AutoCreateFormValue> form={form} layout="vertical" className="section-gap" onFinish={(values) => void submit(values)} requiredMark="optional">
        <Form.Item name="database" label="数据库（可选）" extra="留空使用 default；仅允许字母、数字、下划线和连字符。">
          <Input placeholder="default" maxLength={100} />
        </Form.Item>
        <Form.Item name="prefix" label="表名前缀（可选）" extra="留空使用 orbit_auto_；会自动追加时间戳和随机后缀。">
          <Input placeholder="orbit_auto_" maxLength={100} />
        </Form.Item>
        <div className="form-grid two-columns">
          <Form.Item name="count" label="创建表数量（可选）">
            <InputNumber min={1} max={20} precision={0} placeholder="自动（1 张）" style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item name="rows" label="每表测试行数（可选）">
            <InputNumber min={1} max={100} precision={0} placeholder="自动（5 行）" style={{ width: '100%' }} />
          </Form.Item>
        </div>
        <Typography.Text type="secondary" className="tiny-text">
          默认不设置任何参数，留空即完全使用自动设置。
        </Typography.Text>
        <div className="modal-actions">
          <Button onClick={onClose} disabled={saving}>取消</Button>
          <Button type="primary" htmlType="submit" loading={saving}>自动创建并填充数据</Button>
        </div>
      </Form>
    </>
  );
}

export function AutoCreateTablesModal({ open, onClose, onSubmit }: AutoCreateTablesModalProps) {
  return (
    <Modal title="自动创建 Kudu 表" open={open} onCancel={onClose} footer={null} width={560} destroyOnHidden>
      {open && <AutoCreateForm onClose={onClose} onSubmit={onSubmit} />}
    </Modal>
  );
}
