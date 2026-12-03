xz// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;

import "./IComplianceModule.sol";

/**
 * @title RWAToken
 * @dev Permissioned Real-World Asset token adhering to institutional ERC-3643 constraints.
 * Implements automated compliance gating, administrative address freeze, and lost-key recovery.
 */
contract RWAToken {
    string public name;
    string public symbol;
    uint8 public immutable decimals;
    uint256 public totalSupply;

    address public admin;
    IComplianceModule public compliance;

    mapping(address => uint256) public balanceOf;
    mapping(address => mapping(address => uint256)) public allowance;
    mapping(address => bool) public frozenAddresses;

    event Transfer(address indexed from, address indexed to, uint256 value);
    event Approval(address indexed owner, address indexed spender, uint256 value);
    event AddressFrozen(address indexed target, bool isFrozen);
    event RecoveryTransfer(address indexed lostWallet, address indexed newWallet, uint256 amount);
    event ComplianceUpdated(address indexed newCompliance);

    modifier onlyAdmin() {
        require(msg.sender == admin, "RWA: Caller Not Authorized Admin");
        _;
    }

    constructor(
        string memory _name,
        string memory _symbol,
        uint8 _decimals,
        address _compliance
    ) {
        require(_compliance != address(0), "RWA: Compliance Zero Address");
        name = _name;
        symbol = _symbol;
        decimals = _decimals;
        admin = msg.sender;
        compliance = IComplianceModule(_compliance);
    }

    function setCompliance(address _compliance) external onlyAdmin {
        require(_compliance != address(0), "RWA: Compliance Zero Address");
        compliance = IComplianceModule(_compliance);
        emit ComplianceUpdated(_compliance);
    }

    function transferOwnership(address newAdmin) external onlyAdmin {
        require(newAdmin != address(0), "RWA: Zero Address");
        admin = newAdmin;
    }

    function freezeAddress(address target, bool freeze) external onlyAdmin {
        require(target != address(0), "RWA: Zero Address");
        frozenAddresses[target] = freeze;
        emit AddressFrozen(target, freeze);
    }

    function transfer(address to, uint256 value) public returns (bool) {
        require(!frozenAddresses[msg.sender] && !frozenAddresses[to], "RWA: Address Frozen");
        require(compliance.canTransfer(msg.sender, to, value), "RWA: Transfer Prohibited by Compliance");
        _transfer(msg.sender, to, value);
        return true;
    }

    function approve(address spender, uint256 value) public returns (bool) {
        require(!frozenAddresses[msg.sender] && !frozenAddresses[spender], "RWA: Address Frozen");
        allowance[msg.sender][spender] = value;
        emit Approval(msg.sender, spender, value);
        return true;
    }

    function transferFrom(address from, address to, uint256 value) public returns (bool) {
        require(!frozenAddresses[from] && !frozenAddresses[to] && !frozenAddresses[msg.sender], "RWA: Address Frozen");
        require(compliance.canTransfer(from, to, value), "RWA: Transfer Prohibited by Compliance");

        uint256 currentAllowance = allowance[from][msg.sender];
        require(currentAllowance >= value, "RWA: Insufficient Allowance");
        allowance[from][msg.sender] = currentAllowance - value;

        _transfer(from, to, value);
        return true;
    }

    function mint(address to, uint256 amount) external onlyAdmin returns (bool) {
        require(to != address(0), "RWA: Mint to Zero Address");
        require(!frozenAddresses[to], "RWA: Address Frozen");
        require(compliance.canMint(to, amount), "RWA: Mint Prohibited by Compliance");

        totalSupply += amount;
        balanceOf[to] += amount;
        emit Transfer(address(0), to, amount);
        return true;
    }

    function burn(address from, uint256 amount) external onlyAdmin returns (bool) {
        require(from != address(0), "RWA: Burn from Zero Address");
        require(!frozenAddresses[from], "RWA: Address Frozen");
        require(compliance.canBurn(from, amount), "RWA: Burn Prohibited by Compliance");

        uint256 accountBalance = balanceOf[from];
        require(accountBalance >= amount, "RWA: Burn Amount Exceeds Balance");
        balanceOf[from] = accountBalance - amount;
        totalSupply -= amount;
        emit Transfer(from, address(0), amount);
        return true;
    }

    /**
     * @notice Legal recovery clawback for lost investor keys or court-ordered recovery.
     * Atomically transfers the entire balance from the compromised/lost wallet to an attested new wallet.
     */
    function recoveryTransfer(address lostWallet, address newWallet) external onlyAdmin returns (bool) {
        require(lostWallet != address(0) && newWallet != address(0), "RWA: Zero Address");
        require(!frozenAddresses[newWallet], "RWA: New Wallet Frozen");
        require(compliance.canTransfer(lostWallet, newWallet, balanceOf[lostWallet]), "RWA: Recovery Prohibited by Compliance");

        uint256 lostBalance = balanceOf[lostWallet];
        require(lostBalance > 0, "RWA: No Balance on Lost Wallet");

        balanceOf[lostWallet] = 0;
        balanceOf[newWallet] += lostBalance;

        emit RecoveryTransfer(lostWallet, newWallet, lostBalance);
        emit Transfer(lostWallet, newWallet, lostBalance);
        return true;
    }

    function _transfer(address from, address to, uint256 value) internal {
        require(to != address(0), "RWA: Transfer to Zero Address");
        uint256 fromBalance = balanceOf[from];
        require(fromBalance >= value, "RWA: Transfer Exceeds Balance");
        balanceOf[from] = fromBalance - value;
        balanceOf[to] += value;
        emit Transfer(from, to, value);
    }
}
