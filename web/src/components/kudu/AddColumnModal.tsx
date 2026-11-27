import { Alert, App, Button, Col, Form, Input, InputNumber, Modal, Row, Select, Space, Switch } from 'antd';
import { useState } from 'react';
import { KUDU_COMPRESSIONS, KUDU_ENCODINGS } from '@/lib/kudu';
import type { KuduColumnDef } from '@/types';

const COLUMN_TYPES = [
  'INT8', 'INT16', 'INT32', 'INT64', 'STRING', 'VARCHAR', 'BOOL', 'FLOAT', 'DOUBLE',
  'BINARY', 'DECIMAL', 'DATE', 'UNIXTIME_MICROS',
];

interface ColumnFormValue {
  name: string;
  type: string;
  nullable: boolean;
  precision?: number;
  scale?: number;
  length?: number;
  encoding?: string;
  compression?: string;
  blockSizeBytes?: number;
  defaultValue?: string;
  comment?: string;
}

interface AddColumnModalProps {
  open: boolean;
  onClose: () => void;
  onSubmit: (column: KuduColumnDef) => Promise<void>;
}

function AddColumnForm({ onClose, onSubmit }: Omit<AddColumnModalProps, 'open'>) {
  const [form] = Form.useForm<ColumnFormValue>();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  const { message } = App.useApp();

  const submit = async (values: ColumnFormValue) => {
    setError(undefined);
    if (!values.nullable && !values.defaultValue?.trim()) {
      setError('非空列必须填写默认值');
      return;
    }
    if (values.type === 'DECIMAL' && (values.scale ?? 0) > (values.precision ?? 0)) {
      setError('Scale 不能大于 Precision');
      return;
    }
    setSaving(true);
    try {
      await onSubmit({
        name: values.name.trim(),
        type: values.type,
        key: false,
        nullable: values.nullable,
        precision: values.type === 'DECIMAL' ? values.precision : null,
        scale: values.type === 'DECIMAL' ? values.scale : null,
        length: values.type === 'VARCHAR' ? values.length : null,
        encoding: values.encoding || null,
        compression: values.compression || null,
        blockSizeBytes: values.blockSizeBytes ?? null,
        defaultValue: values.defaultValue?.trim() || null,
        comment: values.comment?.trim() || null,
      });
    } catch (reason) {
      const text = reason instanceof Error ? reason.message : '添加列任务执行失败';
      setError(text);
      message.error(text);
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      {error && <Alert className="section-gap-small" type="error" showIcon message={error} />}
      <Form
        id="kudu-add-column-form"
        form={form}
        layout="vertical"
        initialValues={{ name: '', type: 'STRING', nullable: true, precision: 12, scale: 2, length: 64, encoding: null, compression: null, blockSizeBytes: null }}
        onFinish={submit}
        requiredMark="optional"
      >
        <Row gutter={16}>
          <Col xs={24} md={12}>
            <Form.Item name="name" label="列名" rules={[{ required: true, whitespace: true, message: '请输入列名' }]}>
              <Input className="mono" placeholder="new_column" autoFocus />
            </Form.Item>
          </Col>
          <Col xs={24} md={12}>
            <Form.Item name="type" label="类型" rules={[{ required: true }]}>
              <Select options={COLUMN_TYPES.map((value) => ({ value }))} />
            </Form.Item>
          </Col>
        </Row>
        <Form.Item noStyle shouldUpdate={(previous, current) => previous.type !== current.type}>
          {({ getFieldValue }) => {
            const type = getFieldValue('type');
            if (type === 'DECIMAL') {
              return (
                <Row gutter={16}>
                  <Col xs={12}>
                    <Form.Item name="precision" label="Precision" rules={[{ required: true, message: '请输入精度' }]}>
                      <InputNumber min={1} max={38} style={{ width: '100%' }} />
                    </Form.Item>
                  </Col>
                  <Col xs={12}>
                    <Form.Item name="scale" label="Scale" rules={[{ required: true, message: '请输入小数位' }]}>
                      <InputNumber min={0} max={38} style={{ width: '100%' }} />
                    </Form.Item>
                  </Col>
                </Row>
              );
            }
            if (type === 'VARCHAR') {
              return (
                <Form.Item name="length" label="Length" rules={[{ required: true, message: '请输入长度' }]}>
                  <InputNumber min={1} style={{ width: '100%' }} />
                </Form.Item>
              );
            }
            return null;
          }}
        </Form.Item>
        <Row gutter={16}>
          <Col xs={24} md={8}>
            <Form.Item name="encoding" label="Encoding">
              <Select allowClear placeholder="默认" options={KUDU_ENCODINGS.map((value) => ({ value }))} />
            </Form.Item>
          </Col>
          <Col xs={24} md={8}>
            <Form.Item name="compression" label="Compression">
              <Select allowClear placeholder="默认" options={KUDU_COMPRESSIONS.map((value) => ({ value }))} />
            </Form.Item>
          </Col>
          <Col xs={24} md={8}>
            <Form.Item name="blockSizeBytes" label="Block Size（字节）">
              <InputNumber min={1} precision={0} style={{ width: '100%' }} placeholder="可选" />
            </Form.Item>
          </Col>
        </Row>
        <Form.Item name="nullable" label="允许 NULL" valuePropName="checked" extra="非空列必须提供默认值。">
          <Switch />
        </Form.Item>
        <Form.Item name="defaultValue" label="默认值">
          <Input placeholder="可选；按字符串提交" />
        </Form.Item>
        <Form.Item name="comment" label="列注释">
          <Input placeholder="可选" />
        </Form.Item>
        <Space direction="vertical" size="middle" className="full-width">
          <Alert type="info" showIcon message="Kudu 不支持添加主键列；结构变更完成后会刷新表描述。" />
          <div className="modal-actions">
            <Button onClick={onClose} disabled={saving}>取消</Button>
            <Button type="primary" htmlType="submit" loading={saving}>添加列</Button>
          </div>
        </Space>
      </Form>
    </>
  );
}

export function AddColumnModal({ open, onClose, onSubmit }: AddColumnModalProps) {
  return (
    <Modal title="添加 Kudu 列" open={open} onCancel={onClose} footer={null} width={560} destroyOnHidden>
      {open && <AddColumnForm onClose={onClose} onSubmit={onSubmit} />}
    </Modal>
  );
}
