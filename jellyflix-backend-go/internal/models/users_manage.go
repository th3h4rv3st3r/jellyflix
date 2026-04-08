package models

type UserProfileUpdateRequest struct {
	Name string `json:"Name"`
}

type UserPasswordChangeRequest struct {
	CurrentPassword string `json:"CurrentPassword"`
	NewPassword     string `json:"NewPassword"`
}

type UserCreateRequest struct {
	Name            string `json:"Name"`
	Password        string `json:"Password"`
	IsAdministrator bool   `json:"IsAdministrator"`
}
