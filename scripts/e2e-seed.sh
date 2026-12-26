# 由 e2e.sh source：啟動假 AD，建立本地管理員。帳號皆為虛構。
export OHJ_LDAP_URL=ldap://127.0.0.1:13890 OHJ_LDAP_ALLOW_PLAINTEXT=true
export OHJ_LDAP_BIND_DN='CN=svc,OU=Service,DC=example,DC=test' OHJ_LDAP_BIND_PASSWORD=svc-password
export OHJ_LDAP_BASE_DN='OU=Users,DC=example,DC=test'
data/bin/devldap >data/devldap-e2e.log 2>&1 & LDAP=$!
printf 'admin-password-1\n' | data/bin/api create-admin admin
