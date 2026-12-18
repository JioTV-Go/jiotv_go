package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/jiotv-go/jiotv_go/v3/pkg/jiohotstar"
	"github.com/jiotv-go/jiotv_go/v3/pkg/utils"
	"github.com/jiotv-go/jiotv_go/v3/pkg/zee5"
)

// Logout logs the user out by removing the saved login credentials file.
// It checks if the file exists before removing to avoid errors.
// Logs messages to provide feedback to the user.
// Returns any errors encountered.
func Logout() error {
	fmt.Println("Deleting existing login file if exists")

	err := utils.Logout()
	if err != nil {
		return err
	}

	fmt.Println("We have successfully logged you out. Please login again.")

	return nil
}

// LoginOTP handles the login flow using OTP.
// It takes the mobile number as input, sends an OTP,
// verifies the entered OTP by the user and logs in the user.
// Returns any error encountered.
func LoginOTP() error {
	fmt.Print("Enter your mobile number: +91 ")
	var mobileNumber string
	fmt.Scanln(&mobileNumber)
	mobileNumber = "+91" + mobileNumber

	fmt.Println("Sending OTP to your mobile number")

	result, err := utils.LoginSendOTP(mobileNumber)
	if err != nil {
		return err
	}

	if result {
		fmt.Println("OTP sent to your mobile number")

		fmt.Print("Enter OTP: ")
		var otp string
		fmt.Scanln(&otp)

		resultOTP, err := utils.LoginVerifyOTP(mobileNumber, otp)
		if err != nil {
			return err
		}

		if resultOTP["status"] == "success" {
			fmt.Println("Login successful")
		} else {
			fmt.Println("Login failed")
		}
	}

	return nil
}

// LogoutZee5 removes saved Zee5 credentials without affecting JioTV login.
func LogoutZee5() error {
	fmt.Println("Clearing saved Zee5 credentials")
	if err := zee5.Logout(); err != nil {
		return err
	}
	fmt.Println("You have been logged out from Zee5.")
	return nil
}

// LoginZee5OTP handles interactive Zee5 OTP login using either mobile number or email.
func LoginZee5OTP() error {
	return loginZee5WithIO(os.Stdin, os.Stdout, zee5.SendOTP, zee5.VerifyOTP)
}

func loginZee5WithIO(
	r io.Reader,
	w io.Writer,
	sendOTP func(string) error,
	verifyOTP func(string, string) (*zee5.Credentials, error),
) error {
	reader := bufio.NewReader(r)

	fmt.Fprint(w, "Enter your Zee5 mobile number (with or without +91) or email: ")
	identifier, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return err
	}
	identifier = strings.TrimSpace(identifier)
	if identifier == "" {
		return fmt.Errorf("mobile number or email is required")
	}

	fmt.Fprintln(w, "Sending Zee5 OTP...")
	if err := sendOTP(identifier); err != nil {
		return err
	}
	fmt.Fprintln(w, "OTP sent successfully")

	fmt.Fprint(w, "Enter OTP: ")
	otp, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return err
	}
	otp = strings.TrimSpace(otp)
	if otp == "" {
		return fmt.Errorf("OTP is required")
	}

	creds, err := verifyOTP(identifier, otp)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "Zee5 login successful (%s)\n", creds.LoginIdentifier)
	return nil
}

// LogoutJioHotstar removes saved JioHotstar credentials without affecting JioTV or Zee5 login.
func LogoutJioHotstar() error {
	fmt.Println("Clearing saved JioHotstar credentials")
	if err := jiohotstar.Logout(); err != nil {
		return err
	}
	fmt.Println("You have been logged out from JioHotstar.")
	return nil
}

// LoginJioHotstarOTP handles interactive JioHotstar OTP login using an Indian mobile number.
func LoginJioHotstarOTP() error {
	return loginJioHotstarWithIO(
		os.Stdin,
		os.Stdout,
		jiohotstar.SendOTP,
		jiohotstar.VerifyOTP,
		jiohotstar.LogoutRestrictedDevice,
	)
}

func loginJioHotstarWithIO(
	r io.Reader,
	w io.Writer,
	sendOTP func(string) error,
	verifyOTP func(string, string) (*jiohotstar.Credentials, error),
	logoutDevice func(string, string) (*jiohotstar.Credentials, error),
) error {
	reader := bufio.NewReader(r)

	fmt.Fprint(w, "Enter your JioHotstar mobile number (+91 10-digit): ")
	phone, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return err
	}
	phone = strings.TrimSpace(phone)
	if phone == "" {
		return fmt.Errorf("mobile number is required")
	}

	fmt.Fprintln(w, "Sending JioHotstar OTP...")
	if err := sendOTP(phone); err != nil {
		return err
	}
	fmt.Fprintln(w, "OTP sent successfully")

	fmt.Fprint(w, "Enter OTP: ")
	otp, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return err
	}
	otp = strings.TrimSpace(otp)
	if otp == "" {
		return fmt.Errorf("OTP is required")
	}

	creds, err := verifyOTP(phone, otp)
	for err != nil {
		var limitErr *jiohotstar.DeviceLimitError
		if !errors.As(err, &limitErr) || len(limitErr.Devices) == 0 || logoutDevice == nil {
			return err
		}

		fmt.Fprintln(w, "\n"+limitErr.Error())
		for i, dev := range limitErr.Devices {
			label := dev.DeviceName
			if label == "" {
				label = "Unknown Device"
			}
			var meta []string
			if dev.DeviceType != "" {
				meta = append(meta, dev.DeviceType)
			}
			if dev.DeviceLocation != "" {
				meta = append(meta, dev.DeviceLocation)
			}
			if dev.DeviceStatus != "" {
				meta = append(meta, dev.DeviceStatus)
			}
			if dev.IsActive {
				meta = append(meta, "Active")
			}
			if len(meta) > 0 {
				fmt.Fprintf(w, "  %d. %s (%s)\n", i+1, label, strings.Join(meta, " · "))
			} else {
				fmt.Fprintf(w, "  %d. %s\n", i+1, label)
			}
		}
		fmt.Fprintf(w, "Select device number to log out (1-%d): ", len(limitErr.Devices))
		choiceStr, readErr := reader.ReadString('\n')
		if readErr != nil && readErr != io.EOF {
			return readErr
		}
		idx, convErr := strconv.Atoi(strings.TrimSpace(choiceStr))
		if convErr != nil || idx < 1 || idx > len(limitErr.Devices) {
			return fmt.Errorf("invalid device selection %q", strings.TrimSpace(choiceStr))
		}
		chosen := limitErr.Devices[idx-1]
		fmt.Fprintf(w, "Logging out %s...\n", chosen.DeviceName)
		creds, err = logoutDevice(chosen.SessionID, chosen.DeviceID)
	}
	fmt.Fprintf(w, "JioHotstar login successful (+91%s)\n", creds.Phone)
	return nil
}
