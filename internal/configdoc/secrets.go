package configdoc

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
	"gopkg.in/yaml.v3"
)

// 口令加密参数：argon2id 派生 AES-256-GCM 密钥，字段值写成 enc:<base64(nonce|密文)>。
const (
	encPrefix     = "enc:"
	kdfName       = "argon2id"
	kdfTime       = 3
	kdfMemory     = 64 * 1024
	kdfThreads    = 2
	checkSentinel = "proxystack-web"
)

// ErrPassphraseRequired 表示文档已加密但没有提供口令。
var ErrPassphraseRequired = errors.New("the file is encrypted; a passphrase is required")

// ErrWrongPassphrase 表示口令不正确。
var ErrWrongPassphrase = errors.New("wrong passphrase")

// secretField 指向文档中的一个凭据字段。Regenerate 为空表示外部凭据（例如上游代理的密码），
// 无法在本机重新生成，「不包含」模式下照常输出（服务端 Reality 私钥在「不包含」模式下也会显式清空）。
type secretField struct {
	Value      *string
	Regenerate func() string
}

// secretFields 列出文档内全部凭据字段。
func secretFields(doc *Document) []secretField {
	fields := []secretField{}
	if doc.Settings != nil {
		fields = append(fields,
			secretField{&doc.Settings.DownloadProxy.Password, nil},
			secretField{&doc.Settings.Notify.Password, nil},
			secretField{&doc.Settings.NodeExport.Token, RandomToken},
		)
	}
	if doc.Safekeep != nil {
		fields = append(fields,
			secretField{&doc.Safekeep.APIKey, nil},
			secretField{&doc.Safekeep.Passphrase, nil},
		)
	}
	for index := range doc.RemoteSources {
		fields = append(fields, secretField{&doc.RemoteSources[index].Token, nil})
	}
	for index := range doc.ManualNodes {
		node := &doc.ManualNodes[index]
		fields = append(fields, secretField{&node.UUID, nil}, secretField{&node.Password, nil}, secretField{&node.AuthPassword, nil})
	}
	for userIndex := range doc.Users {
		user := &doc.Users[userIndex]
		fields = append(fields,
			secretField{&user.UUID, RandomUUID},
			secretField{&user.SSPassword, userShadowsocksKey(doc, user.Name, DefaultProfile)},
			secretField{&user.SubToken, RandomToken},
		)
		for profileIndex := range user.Profiles {
			profile := &user.Profiles[profileIndex]
			fields = append(fields,
				secretField{&profile.UUID, RandomUUID},
				secretField{&profile.SSPassword, userShadowsocksKey(doc, user.Name, profile.Name)},
			)
		}
	}
	for index := range doc.Providers {
		fields = append(fields, secretField{&doc.Providers[index].URL, nil})
	}
	for stackIndex := range doc.Stacks {
		stack := &doc.Stacks[stackIndex]
		for index := range stack.Mihomo.Providers {
			fields = append(fields, secretField{&stack.Mihomo.Providers[index].URL, nil})
		}
		fields = append(fields,
			secretField{&stack.Mihomo.ControllerSecret, RandomSecret},
			secretField{&stack.Xray.Outbound.Password, nil},
		)
		for inboundIndex := range stack.Xray.Inbounds {
			inbound := &stack.Xray.Inbounds[inboundIndex]
			method := inbound.Method
			fields = append(fields,
				secretField{&inbound.Password, func() string { return RandomShadowsocksKey(method) }},
				secretField{&inbound.AuthPassword, RandomPassword},
				secretField{&inbound.RealityPrivateKey, nil},
			)
		}
		for _, listener := range []*Listener{&stack.Mihomo.Socks, &stack.Mihomo.HTTP} {
			for accountIndex := range listener.Accounts {
				fields = append(fields, secretField{&listener.Accounts[accountIndex].Password, RandomPassword})
			}
		}
	}
	for hostIndex := range doc.RemoteHosts {
		host := &doc.RemoteHosts[hostIndex]
		fields = append(fields, secretField{&host.RealityPrivateKey, nil})
		for clientIndex := range host.Clients {
			fields = append(fields, secretField{&host.Clients[clientIndex].UUID, RandomUUID})
		}
	}
	return fields
}

// userShadowsocksKey 返回为用户档案生成 shadowsocks 密码的函数：被 2022 系列入站引用时生成对应长度的密钥。
func userShadowsocksKey(doc *Document, user, profile string) func() string {
	return func() string {
		for _, stack := range doc.Stacks {
			for _, inbound := range stack.Xray.Inbounds {
				if inbound.Protocol != "shadowsocks" {
					continue
				}
				for _, ref := range inbound.Users {
					refProfile := ref.Profile
					if refProfile == "" {
						refProfile = DefaultProfile
					}
					if ref.User == user && refProfile == profile {
						return RandomShadowsocksKey(inbound.Method)
					}
				}
			}
		}
		return RandomPassword()
	}
}

// ApplySecrets 按导出方式处理文档中的凭据。encrypted 模式需要口令。
func ApplySecrets(doc *Document, mode, passphrase string) error {
	doc.Secrets = mode
	doc.Encryption = nil
	switch mode {
	case SecretsPlain:
		return nil
	case SecretsOmitted:
		for _, field := range secretFields(doc) {
			if field.Regenerate != nil && field.Value != nil {
				*field.Value = ""
			}
		}
		for stackIndex := range doc.Stacks {
			for inboundIndex := range doc.Stacks[stackIndex].Xray.Inbounds {
				doc.Stacks[stackIndex].Xray.Inbounds[inboundIndex].RealityPrivateKey = ""
			}
		}
		for hostIndex := range doc.RemoteHosts {
			doc.RemoteHosts[hostIndex].RealityPrivateKey = ""
		}
		return nil
	case SecretsEncrypted:
		if len(passphrase) < 8 {
			return fmt.Errorf("passphrase must be at least 8 characters")
		}
		salt := randomBytes(16)
		key := deriveKey(passphrase, salt, kdfTime, kdfMemory)
		check, err := encryptValue(key, checkSentinel)
		if err != nil {
			return err
		}
		doc.Encryption = &Encryption{
			KDF: kdfName, Salt: base64.StdEncoding.EncodeToString(salt), Time: kdfTime, Memory: kdfMemory, Check: check,
		}
		for _, field := range secretFields(doc) {
			if *field.Value == "" {
				continue
			}
			encrypted, err := encryptValue(key, *field.Value)
			if err != nil {
				return err
			}
			*field.Value = encrypted
		}
		for index := range doc.StandaloneNodes {
			if err := transformNodeSecretsYAML(doc.StandaloneNodes[index].Config.Node, true, func(plain string) (string, error) {
				if strings.HasPrefix(plain, encPrefix) {
					return plain, nil
				}
				return encryptValue(key, plain)
			}); err != nil {
				return err
			}
		}
		for pIndex := range doc.Providers {
			provider := &doc.Providers[pIndex]
			for dnIndex := range provider.DirectNodes {
				dn := &provider.DirectNodes[dnIndex]
				if dn.Config.IsZero() {
					continue
				}
				raw, err := json.Marshal(dn.Config)
				if err != nil {
					return err
				}
				encrypted, err := encryptValue(key, string(raw))
				if err != nil {
					return err
				}
				dn.EncryptedConfig = encrypted
				dn.Config = RawMapping{}
			}
		}
		for stackIndex := range doc.Stacks {
			for pIndex := range doc.Stacks[stackIndex].Mihomo.Providers {
				provider := &doc.Stacks[stackIndex].Mihomo.Providers[pIndex]
				for dnIndex := range provider.DirectNodes {
					dn := &provider.DirectNodes[dnIndex]
					if dn.Config.IsZero() {
						continue
					}
					raw, err := json.Marshal(dn.Config)
					if err != nil {
						return err
					}
					encrypted, err := encryptValue(key, string(raw))
					if err != nil {
						return err
					}
					dn.EncryptedConfig = encrypted
					dn.Config = RawMapping{}
				}
			}
		}
		return nil
	default:
		return fmt.Errorf("unknown secrets mode: %s", mode)
	}
}

// Decrypt 解开加密文档中的凭据字段，之后文档的 secrets 视为 plain。
func Decrypt(doc *Document, passphrase string) error {
	if doc.Secrets != SecretsEncrypted {
		return nil
	}
	if doc.Encryption == nil || doc.Encryption.KDF != kdfName {
		return fmt.Errorf("encryption parameters are missing or unsupported")
	}
	if passphrase == "" {
		return ErrPassphraseRequired
	}
	salt, err := base64.StdEncoding.DecodeString(doc.Encryption.Salt)
	if err != nil {
		return fmt.Errorf("encryption salt is invalid")
	}
	key := deriveKey(passphrase, salt, doc.Encryption.Time, doc.Encryption.Memory)
	if check, err := decryptValue(key, doc.Encryption.Check); err != nil || check != checkSentinel {
		return ErrWrongPassphrase
	}
	for _, field := range secretFields(doc) {
		if !strings.HasPrefix(*field.Value, encPrefix) {
			continue
		}
		plain, err := decryptValue(key, *field.Value)
		if err != nil {
			return ErrWrongPassphrase
		}
		*field.Value = plain
	}
	for index := range doc.StandaloneNodes {
		if err := transformNodeSecretsYAML(doc.StandaloneNodes[index].Config.Node, false, func(val string) (string, error) {
			if !strings.HasPrefix(val, encPrefix) {
				return val, nil
			}
			plain, err := decryptValue(key, val)
			if err != nil {
				return "", ErrWrongPassphrase
			}
			return plain, nil
		}); err != nil {
			return err
		}
	}
	for pIndex := range doc.Providers {
		provider := &doc.Providers[pIndex]
		for dnIndex := range provider.DirectNodes {
			dn := &provider.DirectNodes[dnIndex]
			if dn.EncryptedConfig == "" {
				continue
			}
			plain, err := decryptValue(key, dn.EncryptedConfig)
			if err != nil {
				return ErrWrongPassphrase
			}
			var cfg RawMapping
			if err := json.Unmarshal([]byte(plain), &cfg); err != nil {
				return fmt.Errorf("invalid encrypted direct node config: %w", err)
			}
			dn.Config = cfg
			dn.EncryptedConfig = ""
		}
	}
	for stackIndex := range doc.Stacks {
		for pIndex := range doc.Stacks[stackIndex].Mihomo.Providers {
			provider := &doc.Stacks[stackIndex].Mihomo.Providers[pIndex]
			for dnIndex := range provider.DirectNodes {
				dn := &provider.DirectNodes[dnIndex]
				if dn.EncryptedConfig == "" {
					continue
				}
				plain, err := decryptValue(key, dn.EncryptedConfig)
				if err != nil {
					return ErrWrongPassphrase
				}
				var cfg RawMapping
				if err := json.Unmarshal([]byte(plain), &cfg); err != nil {
					return fmt.Errorf("invalid encrypted direct node config: %w", err)
				}
				dn.Config = cfg
				dn.EncryptedConfig = ""
			}
		}
	}
	doc.Secrets = SecretsPlain
	doc.Encryption = nil
	if doc.Safekeep != nil {
		doc.Safekeep.Normalize()
	}
	return nil
}

// RegenerateMissingSecrets 为空的本机凭据生成新值，返回生成的个数。
func RegenerateMissingSecrets(doc *Document) int {
	count := 0
	for _, field := range secretFields(doc) {
		if field.Regenerate == nil || *field.Value != "" {
			continue
		}
		if !secretNeeded(doc, field.Value) {
			continue
		}
		*field.Value = field.Regenerate()
		count++
	}
	return count
}

// secretNeeded 判断空字段是否需要补齐：用户凭据、controller secret 总是需要，
// 入站密码只在对应协议和认证方式下需要。
func secretNeeded(doc *Document, value *string) bool {
	if doc.Settings != nil && value == &doc.Settings.NodeExport.Token {
		return doc.Settings.NodeExport.Enabled
	}
	for stackIndex := range doc.Stacks {
		for inboundIndex := range doc.Stacks[stackIndex].Xray.Inbounds {
			inbound := &doc.Stacks[stackIndex].Xray.Inbounds[inboundIndex]
			if value == &inbound.Password {
				return inbound.Protocol == "shadowsocks"
			}
			if value == &inbound.AuthPassword {
				return inbound.AuthType == "password"
			}
		}
	}
	return true
}

// MaskSecrets 把文档内凭据替换为固定占位，用于差异展示。
func MaskSecrets(doc *Document) {
	for _, field := range secretFields(doc) {
		if *field.Value != "" {
			*field.Value = "******"
		}
	}
	for index := range doc.StandaloneNodes {
		maskNodeSecretsYAML(doc.StandaloneNodes[index].Config.Node, "******")
	}
	for pIndex := range doc.Providers {
		provider := &doc.Providers[pIndex]
		for dnIndex := range provider.DirectNodes {
			dn := &provider.DirectNodes[dnIndex]
			if dn.EncryptedConfig != "" {
				dn.EncryptedConfig = "******"
			}
			maskRawYAMLSecrets(dn.Config.Node)
		}
	}
	for stackIndex := range doc.Stacks {
		for pIndex := range doc.Stacks[stackIndex].Mihomo.Providers {
			provider := &doc.Stacks[stackIndex].Mihomo.Providers[pIndex]
			for dnIndex := range provider.DirectNodes {
				dn := &provider.DirectNodes[dnIndex]
				if dn.EncryptedConfig != "" {
					dn.EncryptedConfig = "******"
				}
				maskRawYAMLSecrets(dn.Config.Node)
			}
		}
	}
}

func isRawSecretKey(key string) bool {
	normalized := strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(key))
	for _, part := range []string{"password", "passwd", "passphrase", "uuid", "token", "secret", "privatekey", "presharedkey", "authorization"} {
		if strings.Contains(normalized, part) {
			return true
		}
	}
	return (strings.HasSuffix(normalized, "key") && !strings.Contains(normalized, "public")) ||
		normalized == "username" || normalized == "auth" || normalized == "authstr" || normalized == "authstring" ||
		normalized == "psk" || normalized == "headers" || normalized == "shortid" || normalized == "seed" || normalized == "protocolparam"
}

func maskRawYAMLSecrets(node *yaml.Node) {
	if node == nil {
		return
	}
	switch node.Kind {
	case yaml.MappingNode:
		for index := 0; index+1 < len(node.Content); index += 2 {
			key := node.Content[index].Value
			val := node.Content[index+1]
			if isRawSecretKey(key) {
				node.Content[index+1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "******"}
			} else {
				maskRawYAMLSecrets(val)
			}
		}
	case yaml.SequenceNode:
		for _, child := range node.Content {
			maskRawYAMLSecrets(child)
		}
	}
}

func isStandaloneNodeSecretKey(key string) bool {
	normalized := strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(key))
	if normalized == "headers" || normalized == "shortid" {
		return false
	}
	return isRawSecretKey(key)
}

func maskNodeSecretsYAML(node *yaml.Node, placeholder string) {
	if node == nil {
		return
	}
	switch node.Kind {
	case yaml.MappingNode:
		for index := 0; index+1 < len(node.Content); index += 2 {
			key := node.Content[index].Value
			val := node.Content[index+1]
			if isStandaloneNodeSecretKey(key) && val.Kind == yaml.ScalarNode && val.Value != "" {
				node.Content[index+1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: placeholder}
			} else {
				maskNodeSecretsYAML(val, placeholder)
			}
		}
	case yaml.SequenceNode:
		for _, child := range node.Content {
			maskNodeSecretsYAML(child, placeholder)
		}
	}
}

func transformNodeSecretsYAML(node *yaml.Node, onlySecretKeys bool, transform func(string) (string, error)) error {
	if node == nil {
		return nil
	}
	switch node.Kind {
	case yaml.MappingNode:
		for index := 0; index+1 < len(node.Content); index += 2 {
			key := node.Content[index].Value
			val := node.Content[index+1]
			if val.Kind == yaml.ScalarNode && val.Value != "" && (!onlySecretKeys || isStandaloneNodeSecretKey(key)) {
				next, err := transform(val.Value)
				if err != nil {
					return err
				}
				if next != val.Value {
					node.Content[index+1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: next}
				}
			} else if err := transformNodeSecretsYAML(val, onlySecretKeys, transform); err != nil {
				return err
			}
		}
	case yaml.SequenceNode:
		for _, child := range node.Content {
			if err := transformNodeSecretsYAML(child, onlySecretKeys, transform); err != nil {
				return err
			}
		}
	}
	return nil
}

func unmaskNodeSecretsYAML(node *yaml.Node, old *yaml.Node) {
	if node == nil {
		return
	}
	switch node.Kind {
	case yaml.MappingNode:
		for index := 0; index+1 < len(node.Content); index += 2 {
			key := node.Content[index].Value
			val := node.Content[index+1]
			var oldVal *yaml.Node
			if old != nil && old.Kind == yaml.MappingNode {
				for oIdx := 0; oIdx+1 < len(old.Content); oIdx += 2 {
					if old.Content[oIdx].Value == key {
						oldVal = old.Content[oIdx+1]
						break
					}
				}
			}
			if val.Kind == yaml.ScalarNode && val.Value == MaskedValue {
				if oldVal != nil {
					node.Content[index+1] = cloneNode(oldVal)
				} else {
					node.Content[index+1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: ""}
				}
			} else {
				unmaskNodeSecretsYAML(val, oldVal)
			}
		}
	case yaml.SequenceNode:
		for index, child := range node.Content {
			var oldChild *yaml.Node
			if old != nil && old.Kind == yaml.SequenceNode && index < len(old.Content) {
				oldChild = old.Content[index]
			}
			unmaskNodeSecretsYAML(child, oldChild)
		}
	}
}

func deriveKey(passphrase string, salt []byte, time, memory uint32) []byte {
	return argon2.IDKey([]byte(passphrase), salt, time, memory, kdfThreads, 32)
}

func encryptValue(key []byte, plain string) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := randomBytes(gcm.NonceSize())
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return encPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

func decryptValue(key []byte, value string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, encPrefix))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(data) < gcm.NonceSize() {
		return "", errors.New("ciphertext too short")
	}
	plain, err := gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
