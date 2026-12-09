package main

import (
	"errors"
	"net/http"
	"tools/internal/vault"
)

func mnemonicError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, vault.ErrInvalid):
		failure(w, 400, "助记词数据无效")
	case errors.Is(err, vault.ErrMnemonicNeedsSetup):
		failure(w, 409, "请先初始化助记词配置")
	case errors.Is(err, vault.ErrDuplicate):
		failure(w, 409, "助记词条目已存在")
	case errors.Is(err, vault.ErrNotFound):
		failure(w, 404, "助记词条目不存在")
	default:
		failure(w, 500, "数据库操作失败")
	}
}

func (a *application) setupMnemonics(w http.ResponseWriter, r *http.Request) {
	var in vault.MnemonicConfig
	if !decode(w, r, &in) {
		return
	}
	err := a.store.SetupMnemonics(in)
	if errors.Is(err, vault.ErrDuplicate) {
		failure(w, 409, "助记词配置已存在")
		return
	}
	if err != nil {
		mnemonicError(w, err)
		return
	}
	jsonReply(w, 201, object{})
}

func (a *application) migrateMnemonicPIN(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PreviousSalt string               `json:"previousSalt"`
		Config       vault.MnemonicConfig `json:"config"`
	}
	if !decode(w, r, &in) {
		return
	}
	err := a.store.MigrateMnemonicPIN(in.PreviousSalt, in.Config)
	if errors.Is(err, vault.ErrDuplicate) {
		failure(w, 409, "助记词配置已变更，请刷新后重试")
		return
	}
	if err != nil {
		mnemonicError(w, err)
		return
	}
	jsonReply(w, 201, object{})
}

func (a *application) addMnemonic(w http.ResponseWriter, r *http.Request) {
	var in vault.MnemonicInput
	if !decode(w, r, &in) {
		return
	}
	if err := a.store.AddMnemonic(in); err != nil {
		mnemonicError(w, err)
		return
	}
	jsonReply(w, 201, object{})
}

func (a *application) listMnemonics(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.ListMnemonics()
	if err != nil {
		mnemonicError(w, err)
		return
	}
	jsonReply(w, 200, list)
}

func (a *application) deleteMnemonic(w http.ResponseWriter, r *http.Request) {
	a.deleteMnemonicIDs(w, []string{r.PathValue("id")})
}

func (a *application) deleteMnemonics(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if !decode(w, r, &in) {
		return
	}
	a.deleteMnemonicIDs(w, in.IDs)
}

func (a *application) deleteMnemonicIDs(w http.ResponseWriter, ids []string) {
	if err := a.store.DeleteMnemonics(ids); err != nil {
		mnemonicError(w, err)
		return
	}
	jsonReply(w, 200, object{})
}

func (a *application) getMnemonic(w http.ResponseWriter, r *http.Request) {
	entry, err := a.store.GetMnemonic(r.PathValue("id"))
	if err != nil {
		mnemonicError(w, err)
		return
	}
	jsonReply(w, 200, entry)
}
