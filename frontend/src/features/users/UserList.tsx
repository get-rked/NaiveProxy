import React from "react";
import {Button,Popconfirm,Space,Table,Typography} from "antd";
import type {ColumnsType} from "antd/es/table";
import {DeleteOutlined,LinkOutlined,LockOutlined} from "@ant-design/icons";

type Props = {
 users:string[];
 loading:boolean;
 onShowLinks:(username:string)=>void;
 onChangePassword:(username:string)=>void;
 onDelete:(username:string)=>void;
};

export default function UserList({users,loading,onShowLinks,onChangePassword,onDelete}:Props) {
 const columns:ColumnsType<string>=[
  {title:"Логин",dataIndex:"username",key:"username",render:(_,username)=><Typography.Text strong>{username}</Typography.Text>},
  {title:"Действия",key:"actions",align:"right",render:(_,username)=><Space wrap>
   <Button size="small" disabled={loading} icon={<LinkOutlined/>} onClick={()=>onShowLinks(username)}>Ссылки и QR</Button>
   <Button size="small" disabled={loading} icon={<LockOutlined/>} onClick={()=>onChangePassword(username)}>Сменить пароль</Button>
   <Popconfirm title={`Удалить пользователя «${username}»?`} description="Все его данные подключения будут удалены." okText="Удалить" cancelText="Отмена" okButtonProps={{danger:true,loading}} onConfirm={()=>onDelete(username)}>
    <Button danger size="small" disabled={loading} icon={<DeleteOutlined/>}>Удалить</Button>
   </Popconfirm>
  </Space>}
 ];
 return <Table rowKey={username=>username} columns={columns} dataSource={users} loading={loading} pagination={{pageSize:10,showSizeChanger:false}} locale={{emptyText:"Пользователей пока нет"}}/>;
}
